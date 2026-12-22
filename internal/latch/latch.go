// Package latch talks to Latch (api.heylatch.app) for the panel: linking an account, listing and installing the
// scripts in the owner's Library, reading the version manifest and sending the panel report.
//
// Direction of trust: the panel calls Latch; Latch never calls the panel. Answers from Latch are data (versions,
// flags, a download link checked against the netx allow-list). Nothing in them is run, and no path in them is used
// to write files: install locations come from the package's own folder name, validated like any zip entry.
package latch

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/archive"
	"github.com/heylatch/latchadmin/internal/fsx"
	"github.com/heylatch/latchadmin/internal/netx"
	"github.com/heylatch/latchadmin/internal/resources"
)

const base = "https://api.heylatch.app/public/v1"

// baseURL can be changed by tests only.
var baseURL = base

// SetBaseForTest points the client at a test server.
func SetBaseForTest(u string) { baseURL = u }

// ErrUnauthorized means the account key no longer works (revoked on heylatch.app).
var ErrUnauthorized = errors.New("the Latch key was revoked or is invalid")

func call(ctx context.Context, key, method, path string, body, out any) error {
	h := http.Header{}
	if key != "" {
		h.Set("Authorization", "Bearer "+key)
	}
	err := netx.JSON(ctx, method, baseURL+path, h, body, out)
	var he *netx.HTTPError
	if errors.As(err, &he) {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(he.Body, &e)
		if he.Status == http.StatusUnauthorized {
			return ErrUnauthorized
		}
		if e.Error.Message != "" {
			return &APIError{Status: he.Status, Code: e.Error.Code, Message: e.Error.Message}
		}
	}
	return err
}

// APIError is an error answer from Latch, with its English message.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

// ---------- Linking ----------

type DeviceStart struct {
	DeviceCode        string `json:"deviceCode"`
	UserCode          string `json:"userCode"`
	VerifyURL         string `json:"verifyUrl"`
	VerifyURLComplete string `json:"verifyUrlComplete"`
	Interval          int    `json:"interval"`
	ExpiresIn         int    `json:"expiresIn"`
}

// StartLink begins linking; the owner approves userCode on heylatch.app.
func StartLink(ctx context.Context, deviceName string) (DeviceStart, error) {
	var out DeviceStart
	err := call(ctx, "", http.MethodPost, "/device/start", map[string]string{"deviceName": deviceName}, &out)
	return out, err
}

// PollLink returns "pending", "approved" (with the key), "denied" or "expired".
func PollLink(ctx context.Context, deviceCode string) (string, string, error) {
	var out struct {
		Status string `json:"status"`
		Key    string `json:"key"`
	}
	err := call(ctx, "", http.MethodPost, "/device/poll", map[string]string{"deviceCode": deviceCode}, &out)
	return out.Status, out.Key, err
}

type Account struct {
	AccountID   string `json:"accountId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

func Me(ctx context.Context, key string) (Account, error) {
	var out Account
	err := call(ctx, key, http.MethodGet, "/me", nil, &out)
	return out, err
}

// ---------- Library ----------

type LibraryItem struct {
	Script struct {
		ID            string  `json:"id"`
		Slug          string  `json:"slug"`
		Name          string  `json:"name"`
		Ecosystem     string  `json:"ecosystem"`
		LatestVersion *string `json:"latestVersion"`
		// LatestBuild is the build of the newest version's package (a download carries it as "build" in its
		// latch.json). An older Latch API doesn't send it.
		LatestBuild *string `json:"latestBuild"`
	} `json:"script"`
	Workspace struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"workspace"`
	Status string `json:"status"`
	Own    bool   `json:"own"`
}

// Usable reports whether the item can be installed (access active, published, a MafiaHub script).
func (i LibraryItem) Usable() bool {
	return (i.Status == "active" || i.Own) && i.Script.LatestVersion != nil && i.Script.Ecosystem == "mafiahub"
}

// Repackaged reports whether the installed copy has the newest version's number but isn't its package anymore.
// Latch repackages a version under the same number when its protection is refreshed; the license server then tells
// the owner to download it again, and after a while the old package is refused. The rule is the one of `latch pull`:
// same version, Latch names a build, and the installed latch.json names another one or none (a copy downloaded
// before packages carried a build). When Latch names no build (an older API), only the version number counts.
func (i LibraryItem) Repackaged(cur *resources.Latch) bool {
	s := i.Script
	if cur == nil || s.LatestVersion == nil || cur.Version != *s.LatestVersion {
		return false
	}
	return s.LatestBuild != nil && *s.LatestBuild != "" && cur.Build != *s.LatestBuild
}

func Library(ctx context.Context, key string) ([]LibraryItem, error) {
	var out struct {
		Data []LibraryItem `json:"data"`
	}
	err := call(ctx, key, http.MethodGet, "/me/library", nil, &out)
	return out.Data, err
}

// ---------- Installing ----------

// Installed maps script id → the resource that holds it, from each resource's latch.json.
func Installed(serverDir string) map[string]resources.Resource {
	list, _ := resources.List(serverDir)
	out := map[string]resources.Resource{}
	for _, r := range list {
		if r.Latch != nil {
			out[r.Latch.ScriptID] = r
		}
	}
	return out
}

// InstallResult says what Install did.
type InstallResult struct {
	Script   string   `json:"script"`
	Folder   string   `json:"folder"`
	Version  string   `json:"version"`
	Files    int      `json:"files"`
	Kept     []string `json:"kept"`
	UpToDate bool     `json:"upToDate"`
	Updated  bool     `json:"updated"`
	Backup   string   `json:"backup,omitempty"` // the replaced version, under backups/scripts/ ("<folder>/<version>-<time>")
	// Repackaged: the installed copy already had this version number; it was downloaded again because Latch
	// repackaged the version (LibraryItem.Repackaged).
	Repackaged bool `json:"repackaged,omitempty"`
}

var linkRe = regexp.MustCompile(`https?://\S+`)

// checkPackage makes sure the zip is the script and version that was asked for: its latch.json (written by Latch
// into every package) must name them. A package for another script can't replace this one.
func checkPackage(zr *zip.Reader, root, scriptID, version string) error {
	for _, f := range zr.File {
		if f.Name != root+"latch.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		var meta resources.Latch
		if err := json.NewDecoder(io.LimitReader(rc, 64<<10)).Decode(&meta); err != nil {
			return fmt.Errorf("package: latch.json is unreadable: %w", err)
		}
		if meta.ScriptID != scriptID || meta.Version != version {
			return fmt.Errorf("package is for %s %s, not the version asked for", meta.ScriptID, meta.Version)
		}
		return nil
	}
	return errors.New("package has no latch.json; it doesn't look like a Latch package")
}

// DefaultKeep: files a server owner edits inside a resource; an update leaves them alone.
var DefaultKeep = []string{"config.json", "config/**", "data/**", "*.config.json"}

// Install downloads the owner's copy of a script version and puts it into serverDir/resources.
// Same rules as `latch pull`: it never writes through a link and never over a folder that isn't a Latch package.
// The replaced version is kept under backups/scripts/<folder>/ (the newest three).
// A version that is already installed isn't downloaded again, unless Latch repackaged it since (item.Repackaged).
func Install(ctx context.Context, key, serverDir string, item LibraryItem, version string) (InstallResult, error) {
	res := InstallResult{Script: item.Script.Slug, Version: version}
	repackaged := false
	if cur, ok := Installed(serverDir)[item.Script.ID]; ok && cur.Latch.Version == version {
		if repackaged = item.Repackaged(cur.Latch); !repackaged {
			res.Folder, res.UpToDate = cur.Folder, true
			return res, nil
		}
	}
	var dl struct {
		FileName string `json:"fileName"`
		URL      string `json:"url"`
	}
	path := "/me/library/" + url.PathEscape(item.Script.Slug) + "/versions/" + url.PathEscape(version) + "/download"
	if err := call(ctx, key, http.MethodPost, path, nil, &dl); err != nil {
		return res, err
	}
	if strings.HasSuffix(dl.FileName, ".jar") {
		return res, errors.New("this is a Hytale script; LatchAdmin runs MafiaHub servers")
	}
	resp, err := netx.Get(ctx, dl.URL, nil)
	if err != nil {
		// The link is signed: it would let anyone who reads the console log download the package.
		return res, errors.New("package download failed: " + linkRe.ReplaceAllString(err.Error(), "[download link]"))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("package download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return res, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return res, fmt.Errorf("package: %w", err)
	}
	res, err = install(zr, serverDir, item.Script.ID, item.Script.Slug, version)
	res.Repackaged = repackaged && err == nil
	return res, err
}

// install puts a downloaded package into serverDir. The package is unpacked next to resources/ first, the owner's
// files (DefaultKeep) are copied into it from the installed copy, and only then do the folders swap: the old one
// to backups/scripts/, the new one in. A file that can't be moved leaves the installed copy as it was, never a mix
// of two versions.
func install(zr *zip.Reader, serverDir, scriptID, slug, version string) (InstallResult, error) {
	res := InstallResult{Script: slug, Version: version, Kept: []string{}}
	root := archive.CommonRoot(zr.File)
	if err := checkPackage(zr, root, scriptID, version); err != nil {
		return res, err
	}
	folder := strings.TrimSuffix(root, "/")
	if folder == "" {
		folder = slug
	}
	if !resources.ValidFolder(folder) {
		return res, fmt.Errorf("package folder %q isn't a valid resource name", folder)
	}
	// An installed copy may sit under another folder name (e.g. renamed, or disabled): update it in place.
	resDir := filepath.Join(serverDir, "resources")
	if cur, ok := Installed(serverDir)[scriptID]; ok {
		folder = cur.Folder
		if !cur.Enabled {
			resDir = filepath.Join(serverDir, "resources-disabled")
		}
	}
	target := filepath.Join(resDir, folder)
	exists := false
	if info, err := os.Lstat(target); err == nil {
		if archive.IsLink(info) {
			return res, fmt.Errorf("%s is a link to another folder (probably source code); LatchAdmin won't write through it", folder)
		}
		if !info.IsDir() {
			return res, fmt.Errorf("resources/%s exists and isn't a folder; move it away first", folder)
		}
		if _, err := os.Stat(filepath.Join(target, "latch.json")); err != nil {
			entries, _ := os.ReadDir(target)
			if len(entries) > 0 {
				return res, fmt.Errorf("resources/%s exists and isn't a Latch package; move it away first", folder)
			}
		}
		exists = true
		res.Updated = true
	}
	if info, err := os.Lstat(resDir); err == nil && archive.IsLink(info) {
		return res, fmt.Errorf("%s is a link to another folder; LatchAdmin won't write through it", filepath.Base(resDir))
	}

	// Staged outside resources/, so the server never loads a half-written copy as a second resource.
	stageRoot := filepath.Join(serverDir, stagingDir)
	staging := filepath.Join(stageRoot, folder)
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return res, err
	}
	defer func() {
		_ = os.RemoveAll(staging)
		_ = os.Remove(stageRoot) // only if empty
	}()
	out, err := archive.Extract(zr, staging, archive.Options{Prefix: root, MaxBytes: 1 << 30})
	if err != nil {
		return res, err
	}
	res.Folder, res.Files = folder, out.Files
	if exists {
		kept, err := keepFiles(target, staging)
		if err != nil {
			return res, fmt.Errorf("couldn't copy the owner's files of %s into the new version: %w; nothing was changed", folder, err)
		}
		res.Kept = kept
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return res, err
	}
	if !exists {
		if err := fsx.Rename(staging, target); err != nil {
			return res, fsx.InUse(filepath.Base(resDir)+"/"+folder, err)
		}
		return res, nil
	}
	backups := filepath.Join(serverDir, "backups", "scripts", folder)
	if err := os.MkdirAll(backups, 0o755); err != nil {
		return res, err
	}
	old := ""
	if cur, ok := Installed(serverDir)[scriptID]; ok {
		old = cur.Latch.Version
	}
	backup := filepath.Join(backups, safeVersion(old)+"-"+time.Now().Format("20060102-150405"))
	if err := fsx.Rename(target, backup); err != nil {
		return res, fmt.Errorf("%w; nothing was changed", fsx.InUse(filepath.Base(resDir)+"/"+folder, err))
	}
	if err := fsx.Rename(staging, target); err != nil {
		cause := fsx.InUse(filepath.Base(resDir)+"/"+folder, err)
		if perr := fsx.Rename(backup, target); perr != nil {
			return res, fmt.Errorf("%v, and the installed version couldn't be put back either (%v). It is in backups/scripts/%s/%s; move it back to %s/%s by hand", cause, perr, folder, filepath.Base(backup), filepath.Base(resDir), folder)
		}
		return res, fmt.Errorf("%w; nothing was changed", cause)
	}
	res.Backup = folder + "/" + filepath.Base(backup)
	pruneBackups(backups, keepScriptBackups)
	return res, nil
}

// stagingDir is where packages are unpacked before they move into resources/ (inside the server folder, so the
// move is a rename on the same disk).
const stagingDir = ".latch-staging"

// keepScriptBackups is how many replaced versions of each script are kept under backups/scripts/<folder>/.
const keepScriptBackups = 3

// keepFiles copies the files of the installed copy that match DefaultKeep into the staged one, replacing the
// package's own copy of them: the owner's config and data stay as they were. Links are not followed or copied.
func keepFiles(oldDir, newDir string) ([]string, error) {
	var kept []string
	err := filepath.WalkDir(oldDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(oldDir, p)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if !archive.GlobMatch(DefaultKeep, slash) {
			return nil
		}
		dst := filepath.Join(newDir, rel)
		if info, err := os.Lstat(dst); err == nil && (info.IsDir() || archive.IsLink(info)) {
			return nil // the package has a folder or link there: left as it is
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyFile(p, dst); err != nil {
			return err
		}
		if len(kept) < 200 {
			kept = append(kept, slash)
		}
		return nil
	})
	return kept, err
}

// copyFile writes src over dst (through a temporary file next to it).
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	tmp := dst + ".latchadmin-tmp"
	w, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		fsx.ClearReadOnly(dst)
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

var unsafeVersion = regexp.MustCompile(`[^0-9A-Za-z.+-]`)

func safeVersion(v string) string {
	v = unsafeVersion.ReplaceAllString(v, "_")
	if v == "" || len(v) > 40 {
		return "unknown"
	}
	return v
}

var scriptBackupStamp = regexp.MustCompile(`-(\d{8}-\d{6})$`)

// pruneBackups keeps the newest keep backups in one script's backup folder.
func pruneBackups(dir string, keep int) {
	entries, _ := os.ReadDir(dir)
	type item struct{ name, stamp string }
	var list []item
	for _, e := range entries {
		if m := scriptBackupStamp.FindStringSubmatch(e.Name()); e.IsDir() && m != nil {
			list = append(list, item{e.Name(), m[1]})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].stamp > list[j].stamp })
	for i := keep; i < len(list); i++ {
		_ = os.RemoveAll(filepath.Join(dir, list[i].name))
	}
}

// ---------- Manifest and report ----------

type Release struct {
	Version     string  `json:"version"`
	PublishedAt *string `json:"publishedAt"`
	Urgent      bool    `json:"urgent"`
	Note        *string `json:"note"`
}

type Product struct {
	Latest   *string   `json:"latest"`
	Releases []Release `json:"releases"`
}

type Manifest struct {
	Products map[string]Product `json:"products"`
}

// GetManifest reads versions and urgent flags. No key is sent.
func GetManifest(ctx context.Context) (Manifest, error) {
	var m Manifest
	err := call(ctx, "", http.MethodGet, "/latchadmin/manifest", nil, &m)
	return m, err
}

// ReportServer is one game server in the panel report.
type ReportServer struct {
	Game        string         `json:"game"`
	GameVersion *string        `json:"gameVersion"`
	State       string         `json:"state"`
	Scripts     []ReportScript `json:"scripts"`
}

type ReportScript struct {
	ScriptID string `json:"scriptId"`
	Version  string `json:"version"`
}

// Report is everything LatchAdmin ever sends about itself. See docs/TELEMETRY.md.
type Report struct {
	InstanceID   string         `json:"instanceId"`
	Name         string         `json:"name"`
	PanelVersion string         `json:"panelVersion"`
	OS           string         `json:"os"`
	Servers      []ReportServer `json:"servers"`
}

// OSName is the value reported for this build.
func OSName() string {
	switch runtime.GOOS {
	case "windows", "linux":
		return runtime.GOOS
	}
	return "other"
}

// SendReport posts the report and returns the manifest Latch answers with.
func SendReport(ctx context.Context, key string, r Report) (Manifest, error) {
	var m Manifest
	err := call(ctx, key, http.MethodPost, "/me/panel", r, &m)
	return m, err
}
