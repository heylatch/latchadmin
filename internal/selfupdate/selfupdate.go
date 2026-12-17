// Package selfupdate updates the LatchAdmin binary from GitHub releases.
//
// Every release carries SHA256SUMS and SHA256SUMS.sig, an Ed25519 signature made in GitHub Actions with a key that
// exists nowhere else. The public half is below. An update is installed only if the signature checks out and the
// binary's hash is listed. Latch's manifest can say an update exists and whether it's urgent; it can't supply
// the file: binaries come from github.com and must carry this signature.
package selfupdate

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/heylatch/latchadmin/internal/buildinfo"
	"github.com/heylatch/latchadmin/internal/fsx"
	"github.com/heylatch/latchadmin/internal/netx"
)

// PublicKey verifies release signatures.
const PublicKey = "L+to6Jag4F1Wm7EHh8Wqh8GG5JttiOZe59ZPMI9Cbd8="

// AssetName is the release file for this OS and CPU.
func AssetName() string {
	name := "latchadmin-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// Compare compares two x.y.z versions (pre-release suffixes ignored).
func Compare(a, b string) int {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parts(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

// LatestFromGitHub reads the latest release tag from the GitHub API.
func LatestFromGitHub(ctx context.Context) (string, error) {
	var r struct {
		Tag string `json:"tag_name"`
	}
	if err := netx.JSON(ctx, http.MethodGet, "https://api.github.com/repos/"+buildinfo.Repo+"/releases/latest", nil, nil, &r); err != nil {
		return "", err
	}
	return strings.TrimPrefix(r.Tag, "v"), nil
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	res, err := netx.Get(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, limit))
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// VerifySums checks the signature over SHA256SUMS, that the signed file names this version (its first line is
// "# latchadmin <version>", so an older signed release can't be passed off as a newer one) and returns the hash
// listed for asset.
func VerifySums(sums, sig []byte, version, asset string) ([]byte, error) {
	pub, err := base64.StdEncoding.DecodeString(PublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("bad built-in public key")
	}
	rawSig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil {
		return nil, errors.New("signature is not base64")
	}
	if !ed25519.Verify(pub, sums, rawSig) {
		return nil, errors.New("release signature is invalid; the update was refused")
	}
	first, _, _ := bytes.Cut(sums, []byte("\n"))
	if strings.TrimSpace(string(first)) != "# latchadmin "+version {
		return nil, errors.New("signed release is for another version; the update was refused")
	}
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return hex.DecodeString(f[0])
		}
	}
	return nil, fmt.Errorf("%s is not in this release", asset)
}

// Download fetches and verifies version for this platform. It returns the path of the new binary (next to the
// running one) and its verified SHA-256, which Swap checks again.
func Download(ctx context.Context, version string) (string, []byte, error) {
	if !versionRe.MatchString(version) {
		return "", nil, errors.New("bad version")
	}
	if Compare(version, buildinfo.Version) <= 0 {
		return "", nil, errors.New("that version isn't newer than this one")
	}
	base := "https://github.com/" + buildinfo.Repo + "/releases/download/v" + version + "/"
	sums, err := fetch(ctx, base+"SHA256SUMS", 64<<10)
	if err != nil {
		return "", nil, err
	}
	sig, err := fetch(ctx, base+"SHA256SUMS.sig", 4<<10)
	if err != nil {
		return "", nil, err
	}
	want, err := VerifySums(sums, sig, version, AssetName())
	if err != nil {
		return "", nil, err
	}
	exe, err := running()
	if err != nil {
		return "", nil, err
	}
	res, err := netx.Get(ctx, base+AssetName(), nil)
	if err != nil {
		return "", nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("download: HTTP %d", res.StatusCode)
	}
	f, err := os.CreateTemp(filepath.Dir(exe), filepath.Base(exe)+".new-*")
	if err != nil {
		return "", nil, err
	}
	next := f.Name()
	if err := f.Chmod(0o755); err != nil && runtime.GOOS != "windows" {
		f.Close()
		os.Remove(next)
		return "", nil, err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, 200<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && !bytes.Equal(h.Sum(nil), want) {
		err = errors.New("downloaded file doesn't match the signed hash; the update was refused")
	}
	if err != nil {
		os.Remove(next)
		return "", nil, err
	}
	return next, want, nil
}

// Swap puts the downloaded binary in place of the running one, after checking its hash again (it may have waited
// on disk for hours). The old one is kept as <exe>.old. If anything fails the download is deleted, unless it may be
// needed to put a binary back by hand.
func Swap(next string, want []byte) (exe string, err error) {
	keepNext := false
	defer func() {
		if err != nil && !keepNext {
			_ = os.Remove(next)
		}
	}()
	f, err := os.Open(next)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil || !bytes.Equal(h.Sum(nil), want) {
		return "", errors.New("the downloaded update changed on disk; it was refused")
	}
	if exe, err = running(); err != nil {
		return "", err
	}
	keepNext, err = swapFiles(exe, next)
	if err != nil {
		return "", err
	}
	return exe, nil
}

// rename is fsx.Rename; tests replace it to make a move fail.
var rename = fsx.Rename

// swapFiles moves exe to exe.old and next to exe. keepNext is set when both the swap and the move back failed:
// next may be needed to put a binary back by hand.
func swapFiles(exe, next string) (keepNext bool, err error) {
	old := exe + ".old"
	fsx.ClearReadOnly(old)
	_ = os.Remove(old)
	// Windows can rename a running executable but not overwrite it. A virus scanner often holds a new .exe for a
	// moment, so each move is tried again for a few seconds.
	if err := rename(exe, old); err != nil {
		return false, fmt.Errorf("moving the running binary aside: %w; nothing was changed", fsx.InUse(exe, err))
	}
	if err := rename(next, exe); err != nil {
		if rerr := rename(old, exe); rerr != nil {
			// Neither binary is where the service or shortcut starts it: say exactly what to move.
			return true, fmt.Errorf("LATCHADMIN'S BINARY IS MISSING: putting the update in place failed (%v) and moving the previous version back failed too (%v). Before starting LatchAdmin again, rename %s to %s (the previous version) or %s to %s (the update)", err, rerr, old, exe, next, exe)
		}
		return false, fmt.Errorf("putting the update in place: %w; the previous version is back", fsx.InUse(exe, err))
	}
	return false, nil
}

// running is the path of this binary, with links resolved (downloads are put next to it).
func running() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// CleanOld removes what past updates left next to the binary: the previous binary and unused downloads.
func CleanOld() {
	if exe, err := running(); err == nil {
		cleanOld(exe)
	}
}

func cleanOld(exe string) {
	_ = os.Remove(exe + ".old")
	_ = os.Remove(exe + ".new")
	// Downloads are named <exe>.new-<random> (os.CreateTemp). The folder is listed rather than globbed, so a path
	// with [ or * in it can't widen the match.
	entries, _ := os.ReadDir(filepath.Dir(exe))
	prefix := filepath.Base(exe) + ".new-"
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			_ = os.Remove(filepath.Join(filepath.Dir(exe), e.Name()))
		}
	}
}
