package app

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/buildinfo"
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/latch"
	"github.com/heylatch/latchadmin/internal/release"
	"github.com/heylatch/latchadmin/internal/selfupdate"
	"github.com/heylatch/latchadmin/internal/store"
)

func compare(a, b string) int { return selfupdate.Compare(a, b) }

// ProductInfo is what the panel knows about the newest version of the panel or a game.
type ProductInfo struct {
	Latest   string          `json:"latest"`
	Urgent   *latch.Release  `json:"urgent,omitempty"` // newest urgent release newer than what we run, if any
	Releases []latch.Release `json:"releases,omitempty"`
}

type versionCache struct {
	mu        sync.Mutex
	products  map[string]latch.Product
	source    string // "latch" or "direct"
	checkedAt time.Time
	err       string
}

// setManifest stores a manifest from Latch (anonymous GET or the report answer).
func (a *App) setManifest(m latch.Manifest) {
	a.versions.mu.Lock()
	a.versions.products, a.versions.source, a.versions.checkedAt, a.versions.err = m.Products, "latch", time.Now(), ""
	a.versions.mu.Unlock()
}

// checkVersions refreshes the latest versions. With the Latch check off it asks MafiaHub and GitHub directly.
func (a *App) checkVersions(ctx context.Context) {
	var useLatch, linked bool
	a.Store.Read(func(st *store.State) {
		useLatch, linked = st.Settings.CheckLatch, st.Latch.Key != "" && !st.Latch.Disconnected
	})
	if useLatch && !linked {
		if m, err := latch.GetManifest(ctx); err == nil {
			a.setManifest(m)
		} else {
			a.versionError(err)
		}
	} else if !useLatch {
		// What a check can't reach keeps its last known version; the failure is shown.
		found := map[string]latch.Product{}
		var failed []string
		for _, g := range games.All {
			v, err := release.Latest(ctx, g)
			if err == nil {
				found[g.ID] = latch.Product{Latest: &v, Releases: []latch.Release{{Version: v}}}
			} else if g.Exe != "" { // games without a public release fail every time; that's not news
				failed = append(failed, g.Label+": "+err.Error())
			}
		}
		if v, err := selfupdate.LatestFromGitHub(ctx); err == nil && v != "" {
			found["latchadmin"] = latch.Product{Latest: &v, Releases: []latch.Release{{Version: v}}}
		} else if err != nil {
			failed = append(failed, "LatchAdmin (GitHub): "+err.Error())
		}
		a.versions.mu.Lock()
		products := make(map[string]latch.Product, len(a.versions.products)+len(found))
		for k, v := range a.versions.products {
			products[k] = v
		}
		for k, v := range found {
			products[k] = v
		}
		a.versions.products, a.versions.source, a.versions.err = products, "direct", strings.Join(failed, "; ")
		if len(found) > 0 {
			a.versions.checkedAt = time.Now()
		}
		a.versions.mu.Unlock()
	}
	a.versions.mu.Lock()
	verr := a.versions.err
	a.versions.mu.Unlock()
	if verr != "" {
		a.loopFailed(LoopVersionCheck, errors.New(verr))
	}
	a.considerSelfUpdate(ctx)
	a.notifyVersions()
}

func (a *App) versionError(err error) {
	a.versions.mu.Lock()
	a.versions.err = err.Error()
	a.versions.mu.Unlock()
}

// CheckNow refreshes versions immediately (the "Check for updates" button).
func (a *App) CheckNow(ctx context.Context) {
	linked := false
	a.Store.Read(func(st *store.State) { linked = st.Latch.Key != "" && !st.Latch.Disconnected })
	if linked {
		a.report(ctx)
	}
	a.checkVersions(ctx)
}

// CheckSoon refreshes versions in the background (the version source changed).
func (a *App) CheckSoon() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		a.CheckNow(ctx)
	}()
}

// Product returns version info for a product ("latchadmin" or a game id) relative to the version we run.
func (a *App) Product(id, current string) ProductInfo {
	a.versions.mu.Lock()
	p, ok := a.versions.products[id]
	a.versions.mu.Unlock()
	// Version numbers come from Latch or GitHub; anything that isn't a plain x.y.z is ignored.
	if !ok || p.Latest == nil || !validVersion.MatchString(*p.Latest) {
		return ProductInfo{}
	}
	info := ProductInfo{Latest: *p.Latest, Releases: p.Releases}
	for _, r := range p.Releases {
		if !validVersion.MatchString(r.Version) {
			continue
		}
		if r.Urgent && (current == "" || compare(r.Version, current) > 0) {
			rr := r
			info.Urgent = &rr
			break
		}
	}
	return info
}

func (a *App) latestGame(id string) string { return a.Product(id, "").Latest }

var validVersion = regexp.MustCompile(`^\d{1,6}\.\d{1,6}\.\d{1,6}$`)

// VersionsMeta tells the UI where versions came from and when.
func (a *App) VersionsMeta() (string, time.Time, string) {
	a.versions.mu.Lock()
	defer a.versions.mu.Unlock()
	return a.versions.source, a.versions.checkedAt, a.versions.err
}

// ---------- Self-update ----------

// PanelUpdate describes the panel's own update state.
type PanelUpdate struct {
	Current string      `json:"current"`
	Info    ProductInfo `json:"info"`
	Pending string      `json:"pending,omitempty"` // version downloaded and verified, waiting for a quiet moment
	Policy  string      `json:"policy"`
	Dev     bool        `json:"dev"`
	// Wait is set while the downloaded update waits for the running servers to empty.
	Wait *SelfWait `json:"wait,omitempty"`
}

// pendingUpdate is a downloaded, verified panel binary. Its path stays inside the panel.
type pendingUpdate struct {
	path    string
	version string
	hash    []byte
	manual  bool      // queued with "Install now": kept whatever the update policy says
	ready   time.Time // when it was downloaded; a wait for empty servers counts from here
}

func (a *App) PanelUpdate() PanelUpdate {
	var policy string
	var whenEmpty bool
	a.Store.Read(func(st *store.State) { policy, whenEmpty = st.Settings.SelfUpdate, st.Settings.SelfUpdateWhenEmpty })
	pending := ""
	a.mu.Lock()
	p := a.pendingSelf
	a.mu.Unlock()
	if p != nil {
		pending = p.version
	}
	return PanelUpdate{Current: buildinfo.Version, Info: a.Product("latchadmin", buildinfo.Version), Pending: pending, Policy: policy, Dev: buildinfo.IsDev(), Wait: a.selfWait(p, whenEmpty, time.Now())}
}

func (a *App) hasPendingSelf() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pendingSelf != nil
}

// policyAllows reports whether the update policy installs the newest release on its own.
func policyAllows(policy string, urgent bool) bool {
	return policy != "off" && (policy != "urgent" || urgent)
}

// considerSelfUpdate downloads an update the policy allows and queues it.
func (a *App) considerSelfUpdate(ctx context.Context) {
	if buildinfo.IsDev() || a.hasPendingSelf() {
		return
	}
	u := a.PanelUpdate()
	if u.Info.Latest == "" || compare(u.Info.Latest, buildinfo.Version) <= 0 {
		return
	}
	if !policyAllows(u.Policy, u.Info.Urgent != nil) {
		return
	}
	if err := a.PrepareSelfUpdate(ctx, u.Info.Latest, false); err != nil {
		a.Logf("panel update %s: %v", u.Info.Latest, err)
	}
	a.SelfUpdatePolicyChanged() // the policy may have changed during the download
}

// SelfUpdatePolicyChanged drops an update that was downloaded on its own when the policy no longer allows it (and
// deletes the file). One queued with "Install now" stays.
func (a *App) SelfUpdatePolicyChanged() {
	var policy string
	a.Store.Read(func(st *store.State) { policy = st.Settings.SelfUpdate })
	if policyAllows(policy, a.Product("latchadmin", buildinfo.Version).Urgent != nil) {
		return
	}
	a.mu.Lock()
	p := a.pendingSelf
	if p == nil || p.manual {
		a.mu.Unlock()
		return
	}
	a.pendingSelf = nil // an apply that hasn't taken it yet finds nothing
	a.mu.Unlock()
	_ = os.Remove(p.path)
	a.Store.Audit("system", "panel.updateDropped", p.version, map[string]string{"policy": policy})
}

// PrepareSelfUpdate downloads and verifies a release and queues it. It is applied when no server is running or at
// the next scheduled restart (with "only when empty", once every running server is empty), or right away with
// ApplyNow. manual marks it as asked for by a user, so a policy
// change doesn't drop it.
func (a *App) PrepareSelfUpdate(ctx context.Context, version string, manual bool) error {
	a.selfMu.Lock()
	defer a.selfMu.Unlock()
	a.mu.Lock()
	if p := a.pendingSelf; p != nil {
		p.manual = p.manual || manual
		a.mu.Unlock()
		return nil
	}
	a.mu.Unlock()
	path, hash, err := selfupdate.Download(ctx, version)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.pendingSelf = &pendingUpdate{path: path, version: version, hash: hash, manual: manual, ready: time.Now()}
	a.mu.Unlock()
	a.Store.Audit("system", "panel.updateReady", version, nil)
	return nil
}

// ErrJobsRunning: a panel update waits for installs and game updates to finish.
var ErrJobsRunning = errors.New("an install or update is running; install the panel update when it has finished")

// applySelfUpdate stops every server (they restart with the panel), swaps the binary and restarts. It does nothing
// while a job runs (an install or game update must not be cut off); the update stays queued.
func (a *App) applySelfUpdate(_ context.Context) {
	a.selfMu.Lock()
	defer a.selfMu.Unlock()
	if a.Jobs.Busy() {
		return
	}
	a.mu.Lock()
	p := a.pendingSelf
	a.pendingSelf = nil // taken: a second apply does nothing
	a.mu.Unlock()
	if p == nil {
		return
	}
	a.Logf("installing panel update %s", p.version)
	a.Shutdown()
	exe, err := selfupdate.Swap(p.path, p.hash)
	if err != nil {
		a.Logf("panel update failed: %v", err)
		a.Store.Audit("system", "panel.updateFailed", p.version, map[string]string{"error": err.Error()})
		a.reopen()
		a.Boot()
		return
	}
	a.Store.Audit("system", "panel.updated", p.version, nil)
	if a.Restart != nil {
		a.Restart(exe)
	}
}

// ApplyNow installs a prepared update immediately, restarting running servers. It refuses while a job runs.
func (a *App) ApplyNow(ctx context.Context) error {
	if a.Jobs.Busy() {
		return ErrJobsRunning
	}
	go a.applySelfUpdate(ctx)
	return nil
}

// Compare compares two x.y.z versions.
func Compare(a, b string) int { return compare(a, b) }
