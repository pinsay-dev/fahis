package doctor

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec // upstream manifests publish SHA-1; it is checked in addition to the locked SHA-256
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/download"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

const (
	markerName       = ".fahis-installed.json"
	licensesFileName = "licenses.json"
	verifyTimeout    = 30 * time.Second
	manifestTimeout  = 2 * time.Minute
)

var pkgPathRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+(;[A-Za-z0-9_.-]+)*$`)

// InstallOptions configure BuildPlan and Install (SPEC §16.2, §16.3).
type InstallOptions struct {
	Home         string            // $FAHIS_HOME; the managed SDK is Home/android-sdk
	SDKRoot      string            // --sdk-root; when set and not the managed root the install is refused
	Yes          bool              // authorizes the plan only, never a licence
	Accept       map[string]string // licence id -> sha256 from --accept-license
	Interactive  bool              // stdin and stdout are terminals
	In           io.Reader
	Out          io.Writer
	Offline      bool   // no network: only already downloaded, verified archives
	Image        string // --image: a locked system image package; empty means the AVD's own image
	AVD          string // --avd: a locked AVD name; empty means the default AVD
	Client       *http.Client
	GOOS, GOARCH string
	Lang         i18n.Lang // language of the no-emulator error; empty means English
	Lock         buildinfo.Lock
	Now          func() time.Time

	limits *extractLimits // test seam
}

// PlannedPackage is one package the installer will place under the managed SDK.
type PlannedPackage struct {
	Path     string
	Revision string
	License  string
	URL      string
	Size     int64
	SHA1     string
	SHA256   string
	Dir      string // install directory relative to the managed SDK root, slash separated
	ABI      string // system images only
}

// PlannedLicense is one licence the plan needs accepted.
type PlannedLicense struct {
	ID         string
	SHA256     string // of the exact text the installer identified (the locked hash when offline)
	LockSHA256 string
	Changed    bool   // the upstream text differs from the lock
	Text       string // empty when offline
	Source     string // manifest URL
	Packages   []string
}

// Plan is the printed install plan.
type Plan struct {
	Packages  []PlannedPackage
	DiskBytes int64
	Location  string
	Licenses  []PlannedLicense
	AVD       buildinfo.AVDSpec
	Offline   bool

	abi string
}

func (o InstallOptions) goos() string {
	if o.GOOS != "" {
		return o.GOOS
	}
	return runtime.GOOS
}

func (o InstallOptions) goarch() string {
	if o.GOARCH != "" {
		return o.GOARCH
	}
	return runtime.GOARCH
}

func (o InstallOptions) now() time.Time {
	if o.Now != nil {
		return o.Now().UTC()
	}
	return time.Now().UTC()
}

func (o InstallOptions) managedRoot() string { return filepath.Join(o.Home, "android-sdk") }

func prereq(format string, a ...any) error {
	return errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf(format, a...))
}

func (o InstallOptions) checkManaged() error {
	if strings.TrimSpace(o.Home) == "" {
		return errcode.New(errcode.InvalidInput, "FAHIS_HOME is required for doctor --fix")
	}
	if o.SDKRoot != "" {
		a, err1 := filepath.Abs(o.SDKRoot)
		b, err2 := filepath.Abs(o.managedRoot())
		if err1 != nil || err2 != nil || filepath.Clean(a) != filepath.Clean(b) {
			return prereq("externally managed SDK at %s: doctor --fix installs only into %s", o.SDKRoot, o.managedRoot())
		}
	}
	// A symlinked managed root would carry every change into another directory (Install re-checks it when it
	// opens the root).
	if info, err := os.Lstat(o.managedRoot()); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return symlinkDenied(o.managedRoot())
	}
	return nil
}

// openManaged prepares Home/android-sdk for Install: Home is created if missing (it may be a symlink: the user's
// choice of home), the managed root must be a real directory (made with os.Mkdir when missing), and the returned
// *os.Root confines every later change to it.
func (o InstallOptions) openManaged() (*os.Root, error) {
	if err := os.MkdirAll(o.Home, 0o700); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "create FAHIS_HOME", err)
	}
	return openRealDir(o.managedRoot(), o.managedRoot(), true)
}

const (
	downloadsDir = ".downloads"
	stagingDir   = ".staging"
)

// preflight refuses, before anything is written, any symlink on a path Install may change: the cache, staging,
// licence records, each planned package directory and the AVD files.
func preflight(root *os.Root, p *Plan) error {
	rels := []string{downloadsDir, stagingDir, licensesFileName, "avd",
		filepath.Join("avd", p.AVD.Name+".ini"), filepath.Join("avd", p.AVD.Name+".avd")}
	for _, k := range p.Packages {
		rels = append(rels, filepath.FromSlash(k.Dir))
	}
	for _, rel := range rels {
		if err := checkNoLinks(root, rel); err != nil {
			return err
		}
	}
	return nil
}

// hostVocab maps Go's GOOS/GOARCH to the repository's host-os/host-arch vocabulary.
func hostVocab(goos, goarch string) (osName, arch string, err error) {
	switch goos {
	case "darwin":
		osName = "macosx"
	case "linux", "windows":
		osName = goos
	default:
		return "", "", prereq("no Android SDK archives for %s/%s", goos, goarch)
	}
	switch goarch {
	case "arm64":
		arch = "aarch64"
	case "amd64":
		arch = "x64"
	default:
		return "", "", prereq("no Android SDK archives for %s/%s", goos, goarch)
	}
	return osName, arch, nil
}

func resolveURL(base *url.URL, ref string) string {
	u, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(u).String()
}

// hostArchives returns the archives of p that apply to the host.
func hostArchives(p buildinfo.SDKPackage, osName, arch string) []buildinfo.SDKArchive {
	var found []buildinfo.SDKArchive
	for _, a := range p.Archives {
		if (a.HostOS == "" || a.HostOS == osName) && (a.HostArch == "" || a.HostArch == arch) {
			found = append(found, a)
		}
	}
	return found
}

// EmulatorAvailable reports whether the locked emulator package has exactly one qualified archive for the host
// (the matching selectLocked uses).
func EmulatorAvailable(lock buildinfo.Lock, goos, goarch string) bool {
	if lock.AndroidSDK == nil {
		return false
	}
	osName, arch, err := hostVocab(goos, goarch)
	if err != nil {
		return false
	}
	for _, p := range lock.AndroidSDK.Packages {
		if p.Path != "emulator" {
			continue
		}
		found := hostArchives(p, osName, arch)
		return len(found) == 1 && found[0].Qualified()
	}
	return false
}

// selectLocked returns the locked package and the one archive for this host.
func selectLocked(sdk *buildinfo.AndroidSDK, path, osName, arch string) (buildinfo.SDKPackage, buildinfo.SDKArchive, error) {
	for _, p := range sdk.Packages {
		if p.Path != path {
			continue
		}
		if !pkgPathRE.MatchString(p.Path) {
			return p, buildinfo.SDKArchive{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("locked package path %q is not valid", p.Path))
		}
		found := hostArchives(p, osName, arch)
		if len(found) != 1 {
			return p, buildinfo.SDKArchive{}, prereq("archive not qualified for %s/%s: %s has %d locked archives for this host", osName, arch, path, len(found))
		}
		if !found[0].Qualified() {
			return p, found[0], prereq("archive not qualified for %s/%s: %s has no release-lock sha256", osName, arch, path)
		}
		return p, found[0], nil
	}
	return buildinfo.SDKPackage{}, buildinfo.SDKArchive{}, prereq("the release lock has no package %s", path)
}

func (o InstallOptions) httpClient() *http.Client {
	c := http.Client{Timeout: manifestTimeout}
	if o.Client != nil {
		c = *o.Client
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 {
			return errcode.New(errcode.PolicyDenied, "manifest request exceeded 5 redirects")
		}
		return checkManifestURL(req.URL)
	}
	return &c
}

// sdkHosts is the only host SDK manifests and archives may come from, on every redirect. Tests add their TLS
// fixture host here.
var sdkHosts = []string{"dl.google.com"}

func checkManifestURL(u *url.URL) error {
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return errcode.New(errcode.PolicyDenied, "manifest URL must use https")
	}
	for _, h := range sdkHosts {
		if strings.EqualFold(u.Host, h) || strings.EqualFold(u.Hostname(), h) {
			return nil
		}
	}
	return errcode.New(errcode.PolicyDenied, fmt.Sprintf("manifest host %q is not allowed", u.Hostname()))
}

func (o InstallOptions) fetchManifest(ctx context.Context, rawURL, wantNS string) (*Repository, *url.URL, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, nil, errcode.Wrap(errcode.InvalidInput, "manifest URL", err)
	}
	if err := checkManifestURL(u); err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, errcode.Wrap(errcode.InvalidInput, "build manifest request", err)
	}
	resp, err := o.httpClient().Do(req)
	if err != nil {
		if _, ok := errcode.As(err); ok {
			return nil, nil, err
		}
		return nil, nil, errcode.Wrap(errcode.DriverError, "fetch Android repository manifest", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, errcode.New(errcode.DriverError, fmt.Sprintf("Android repository manifest HTTP %d", resp.StatusCode))
	}
	repo, err := ParseRepositoryContext(ctx, resp.Body, wantNS)
	if err != nil {
		return nil, nil, err
	}
	return repo, u, nil
}

// lockedAVD returns the locked AVD named name (empty: the default one); anything else is INVALID_INPUT listing
// the locked names.
func lockedAVD(sdk *buildinfo.AndroidSDK, name string) (buildinfo.AVDSpec, error) {
	locked := []buildinfo.AVDSpec{sdk.AVD}
	if sdk.TVAVD != nil {
		locked = append(locked, *sdk.TVAVD)
	}
	var names []string
	for _, a := range locked {
		if name == "" || a.Name == name {
			return a, nil
		}
		names = append(names, a.Name)
	}
	return buildinfo.AVDSpec{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("--avd %q is not a locked AVD; locked: %s", name, strings.Join(names, ", ")))
}

// checkImage requires --image to be a locked system image package of spec's API level and tag and of the host's ABI.
func checkImage(sdk *buildinfo.AndroidSDK, image string, spec buildinfo.AVDSpec, hostABI string) error {
	if image == "" {
		return nil
	}
	var locked []string
	for _, p := range sdk.Packages {
		if !strings.HasPrefix(p.Path, "system-images;") {
			continue
		}
		if p.Path == image {
			if !strings.HasPrefix(image, fmt.Sprintf("system-images;android-%d;%s;", spec.APILevel, spec.Tag)) {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("--image %q is not the image of AVD %s (android-%d, %s)", image, spec.Name, spec.APILevel, spec.Tag))
			}
			if parts := strings.Split(image, ";"); len(parts) < 4 || parts[3] != hostABI {
				got := ""
				if len(parts) >= 4 {
					got = parts[3]
				}
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("--image %s is for %s; this host runs %s images", image, got, hostABI))
			}
			return nil
		}
		locked = append(locked, p.Path)
	}
	return errcode.New(errcode.InvalidInput, fmt.Sprintf("--image %q is not a locked package; locked: %s", image, strings.Join(locked, ", ")))
}

func imagePath(spec buildinfo.AVDSpec, abi string) string {
	return fmt.Sprintf("system-images;android-%d;%s;%s", spec.APILevel, spec.Tag, abi)
}

// BuildPlan resolves the locked packages for this host and, unless Offline, checks each against the official
// repository manifests: the locked revision, licence, URL, size and sha1 must all match. It never falls back to a
// newer revision.
func BuildPlan(ctx context.Context, o InstallOptions) (*Plan, error) {
	if err := o.checkManaged(); err != nil {
		return nil, err
	}
	sdk := o.Lock.AndroidSDK
	if sdk == nil {
		return nil, prereq("the release lock has no Android SDK entry")
	}
	osName, arch, err := hostVocab(o.goos(), o.goarch())
	if err != nil {
		return nil, err
	}
	abi := "x86_64"
	if arch == "aarch64" {
		abi = "arm64-v8a"
	}
	avd, err := lockedAVD(sdk, o.AVD)
	if err != nil {
		return nil, err
	}
	if err := checkImage(sdk, o.Image, avd, abi); err != nil {
		return nil, err
	}
	if !EmulatorAvailable(o.Lock, o.goos(), o.goarch()) {
		lang := o.Lang
		if lang == "" {
			lang = i18n.EN
		}
		return nil, prereq("%s", i18n.T(lang, "doctor.fix.noemulator", o.goos(), o.goarch()))
	}
	wanted := []string{"platform-tools", "emulator", imagePath(avd, abi)}
	plan := &Plan{Location: o.managedRoot(), AVD: avd, Offline: o.Offline, abi: abi}

	type manifest struct {
		repo *Repository
		base *url.URL
		src  string
	}
	manifests := map[string]*manifest{}
	load := func(rawURL, ns string) (*manifest, error) {
		if m, ok := manifests[rawURL]; ok {
			return m, nil
		}
		repo, base, err := o.fetchManifest(ctx, rawURL, ns)
		if err != nil {
			return nil, err
		}
		m := &manifest{repo, base, rawURL}
		manifests[rawURL] = m
		return m, nil
	}

	licenses := map[string]*PlannedLicense{}
	for _, path := range wanted {
		lp, la, err := selectLocked(sdk, path, osName, arch)
		if err != nil {
			return nil, err
		}
		pp := PlannedPackage{
			Path: lp.Path, Revision: lp.Revision, License: lp.License, URL: la.URL, Size: la.Size,
			SHA1: la.SHA1, SHA256: la.SHA256, Dir: strings.ReplaceAll(lp.Path, ";", "/"),
		}
		if strings.HasPrefix(path, "system-images;") {
			pp.ABI = abi
		}
		lockHash := sdk.Licenses[lp.License]
		pl := licenses[lp.License]
		if pl == nil {
			pl = &PlannedLicense{ID: lp.License, SHA256: lockHash, LockSHA256: lockHash}
			licenses[lp.License] = pl
		}
		pl.Packages = append(pl.Packages, lp.Path)

		if !o.Offline {
			manURL, ns := sdk.RepositoryURL, sdk.Namespaces.Repository
			if strings.HasPrefix(path, "system-images;") {
				manURL, ns = imageManifestURL(sdk, path), sdk.Namespaces.SysImg
			}
			m, err := load(manURL, ns)
			if err != nil {
				return nil, err
			}
			if err := checkAgainstManifest(m.repo, m.base, lp, la); err != nil {
				return nil, err
			}
			text, ok := m.repo.Licenses[lp.License]
			if !ok {
				return nil, prereq("licence %s of %s is missing from the repository manifest", lp.License, lp.Path)
			}
			h := LicenseHash(text)
			if pl.Text != "" && pl.SHA256 != h {
				return nil, prereq("licence %s has different texts in the repository manifests", lp.License)
			}
			pl.Text, pl.SHA256, pl.Source = text, h, m.src
			pl.Changed = h != lockHash
		} else if pl.Source == "" {
			pl.Source = sdk.RepositoryURL
			if strings.HasPrefix(path, "system-images;") {
				pl.Source = imageManifestURL(sdk, path)
			}
		}
		plan.Packages = append(plan.Packages, pp)
		// The cached archive is kept; staging is renamed into place, so one unpacked copy exists at peak.
		unpacked := la.UnpackedSize
		if unpacked <= 0 {
			unpacked = 8 * pp.Size // not measured: conservative
		}
		plan.DiskBytes += pp.Size + unpacked
	}
	plan.DiskBytes += avdDataBytes(avd)
	for _, pl := range licenses {
		plan.Licenses = append(plan.Licenses, *pl)
	}
	slices.SortFunc(plan.Licenses, func(a, b PlannedLicense) int { return strings.Compare(a.ID, b.ID) })
	return plan, nil
}

// avdDataEstimate is the data partition assumed when the AVD spec names none.
const avdDataEstimate = 6 << 30

// avdDataBytes is the data partition WriteAVD sets (disk.dataPartition.size, in MiB).
func avdDataBytes(spec buildinfo.AVDSpec) int64 {
	if spec.DataPartitionMb > 0 {
		return int64(spec.DataPartitionMb) << 20
	}
	return avdDataEstimate
}

// imageManifestURL is the system image manifest for the package's tag (android-tv has its own).
func imageManifestURL(sdk *buildinfo.AndroidSDK, path string) string {
	if parts := strings.Split(path, ";"); len(parts) > 2 && parts[2] == "android-tv" && sdk.TVSystemImageRepositoryURL != "" {
		return sdk.TVSystemImageRepositoryURL
	}
	return sdk.SystemImageRepositoryURL
}

func checkAgainstManifest(repo *Repository, base *url.URL, lp buildinfo.SDKPackage, la buildinfo.SDKArchive) error {
	want, err := ParseRevision(lp.Revision)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "locked revision of "+lp.Path, err)
	}
	var remote *RemotePackage
	for _, p := range repo.find(lp.Path) {
		if p.Revision == want {
			p := p
			remote = &p
			break
		}
	}
	if remote == nil {
		return prereq("locked revision %s of %s is missing upstream", lp.Revision, lp.Path)
	}
	if remote.License != lp.License {
		return prereq("%s uses licence %q upstream, the lock says %q", lp.Path, remote.License, lp.License)
	}
	for _, a := range remote.Archives {
		if resolveURL(base, a.URL) != la.URL {
			continue
		}
		if a.SHA1 != la.SHA1 {
			return prereq("sha1 mismatch for %s: upstream %s, lock %s", lp.Path, a.SHA1, la.SHA1)
		}
		if a.Size != la.Size {
			return prereq("size mismatch for %s: upstream %d, lock %d", lp.Path, a.Size, la.Size)
		}
		return nil
	}
	return prereq("locked archive %s of %s is missing upstream", la.URL, lp.Path)
}

// Print writes the install plan (SPEC §16.2).
func (p *Plan) Print(w io.Writer, lang i18n.Lang) {
	pf := func(id string, a ...any) { _, _ = fmt.Fprintln(w, i18n.T(lang, id, a...)) }
	home := filepath.Dir(p.Location)
	pf("doctor.fix.plan.title")
	pf("doctor.fix.plan.location", p.Location)
	for _, k := range p.Packages {
		pf("doctor.fix.plan.package", k.Path, k.Revision, k.License)
		pf("doctor.fix.plan.source", k.URL)
		pf("doctor.fix.plan.size", k.Size, k.SHA1, k.SHA256)
	}
	pf("doctor.fix.plan.disk", p.DiskBytes)
	pf("doctor.fix.plan.licenses")
	for _, l := range p.Licenses {
		pf("doctor.fix.plan.license", l.ID, l.SHA256)
		if l.Changed {
			pf("doctor.fix.plan.license.changed", l.ID, l.LockSHA256)
		}
		if path, ok := writeLicenseText(home, l); ok {
			pf("doctor.fix.plan.license.text", path)
		} else {
			pf("doctor.fix.plan.license.notext")
		}
	}
	a := p.AVD
	pf("doctor.fix.plan.avd", a.Name, a.APILevel, a.Tag, a.Device, a.RAMMb, a.DataPartitionMb, a.LCDWidth, a.LCDHeight, a.LCDDensity,
		filepath.Join(p.Location, "avd", a.Name+".avd"))
	pf("doctor.fix.plan.helpers")
}

var licenseIDRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// writeLicenseText writes the licence's manifest text to <home>/licenses/<id>.txt and returns the path. It
// reports false when there is no text, the id is not a safe file name, or the file cannot be written.
func writeLicenseText(home string, l PlannedLicense) (string, bool) {
	if l.Text == "" || l.ID == "." || l.ID == ".." || !licenseIDRE.MatchString(l.ID) || home == "" {
		return "", false
	}
	dir := filepath.Join(home, "licenses")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", false
	}
	defer root.Close()
	name := l.ID + ".txt"
	if err := writeFileAtomic(root, name, []byte(l.Text), 0o600); err != nil {
		return "", false
	}
	abs, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return "", false
	}
	return abs, true
}

// LicenseRecord is one acceptance in Home/android-sdk/licenses.json.
type LicenseRecord struct {
	ID         string `json:"id"`
	SHA256     string `json:"sha256"`
	AcceptedAt string `json:"acceptedAt"`
	Source     string `json:"source"`
	Mode       string `json:"mode"` // "interactive" or "flag"
}

func readLicenseRecords(root *os.Root, path string) ([]LicenseRecord, error) {
	b, err := root.ReadFile(licensesFileName)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "read licence records", err)
	}
	var recs []LicenseRecord
	if err := json.Unmarshal(b, &recs); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, path+" is not valid JSON; move it aside and accept the licences again", err)
	}
	return recs, nil
}

func policyDenied(id, hash, why string) error {
	return errcode.New(errcode.PolicyDenied, fmt.Sprintf("licence %s not accepted (%s): pass --accept-license %s=%s after reading the text", id, why, id, hash))
}

// acceptLicenses applies SPEC §16.3: a licence is accepted by a previous record with the same id and hash, by
// --accept-license ID=SHA256, or interactively after its full text was printed. --yes never counts.
func (o InstallOptions) acceptLicenses(root *os.Root, p *Plan, in *bufio.Reader) error {
	path := filepath.Join(o.managedRoot(), licensesFileName)
	recs, err := readLicenseRecords(root, path)
	if err != nil {
		return err
	}
	changed := false
	for _, l := range p.Licenses {
		if slices.ContainsFunc(recs, func(r LicenseRecord) bool { return r.ID == l.ID && r.SHA256 == l.SHA256 }) {
			continue
		}
		mode := ""
		if h, ok := o.Accept[l.ID]; ok {
			if strings.ToLower(strings.TrimSpace(h)) != l.SHA256 {
				return policyDenied(l.ID, l.SHA256, "the given sha256 does not match the licence text")
			}
			mode = "flag"
		} else if o.Interactive && l.Text != "" && o.Out != nil {
			_, _ = fmt.Fprintf(o.Out, "\n%s\n", l.Text)
			_, _ = fmt.Fprint(o.Out, i18n.T(i18n.EN, "doctor.fix.prompt.license", l.ID, l.SHA256))
			line, _ := in.ReadString('\n')
			if strings.ToLower(strings.TrimSpace(line)) != "yes" {
				return policyDenied(l.ID, l.SHA256, "not accepted at the prompt")
			}
			mode = "interactive"
		} else {
			return policyDenied(l.ID, l.SHA256, "no acceptance given")
		}
		recs = append(recs, LicenseRecord{ID: l.ID, SHA256: l.SHA256, AcceptedAt: o.now().Format(time.RFC3339), Source: l.Source, Mode: mode})
		changed = true
	}
	if !changed {
		return nil
	}
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "encode licence records", err)
	}
	return writeFileAtomic(root, licensesFileName, append(b, '\n'), 0o600)
}

type installMarker struct {
	Path        string `json:"path"`
	Revision    string `json:"revision"`
	SHA256      string `json:"sha256"`
	InstalledAt string `json:"installedAt"`
}

func installed(root *os.Root, k PlannedPackage) bool {
	b, err := root.ReadFile(filepath.Join(filepath.FromSlash(k.Dir), markerName))
	if err != nil {
		return false
	}
	var m installMarker
	return json.Unmarshal(b, &m) == nil && m.Path == k.Path && m.Revision == k.Revision && m.SHA256 == k.SHA256
}

// Install carries out p: confirmation, licence acceptance, verified download, safe extraction, package metadata,
// executable checks and the AVD. A package without its marker file is never treated as installed.
func Install(ctx context.Context, o InstallOptions, p *Plan) error {
	if err := o.checkManaged(); err != nil {
		return err
	}
	in := bufio.NewReader(o.In)
	if o.In == nil {
		in = bufio.NewReader(strings.NewReader(""))
	}
	if !o.Yes {
		if !o.Interactive || o.Out == nil {
			return prereq("re-run with --yes to authorize the install plan")
		}
		_, _ = fmt.Fprint(o.Out, i18n.T(i18n.EN, "doctor.fix.prompt.proceed"))
		line, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return errcode.New(errcode.PolicyDenied, "install plan not confirmed")
		}
	}
	cfg, err := checkAVD(p.AVD, p.abi)
	if err != nil {
		return err
	}
	root, err := o.openManaged()
	if err != nil {
		return err
	}
	defer root.Close()
	// Nothing, licence records included, is written before the whole tree passed the preflight.
	if err := preflight(root, p); err != nil {
		return err
	}
	if err := o.acceptLicenses(root, p, in); err != nil {
		return err
	}
	if err := root.RemoveAll(stagingDir); err != nil {
		return errcode.Wrap(errcode.DriverError, "clear the staging directory", err)
	}
	defer func() { _ = root.RemoveAll(stagingDir) }() // runs before root.Close

	for _, k := range p.Packages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if installed(root, k) {
			continue
		}
		if err := o.installPackage(ctx, root, k); err != nil {
			return err
		}
	}
	return writeAVD(root, o.managedRoot(), p.AVD, cfg)
}

func archiveRel(k PlannedPackage) string { return filepath.Join(downloadsDir, k.SHA256+".zip") }

func hashFile(root *os.Root, rel string) (sum256, sum1 string, size int64, err error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return "", "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", "", 0, errors.New("not a regular file")
	}
	f, err := root.Open(rel)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()
	h256, h1 := sha256.New(), sha1.New() //nolint:gosec
	size, err = io.Copy(io.MultiWriter(h256, h1), f)
	return hex.EncodeToString(h256.Sum(nil)), hex.EncodeToString(h1.Sum(nil)), size, err
}

// ensureArchive makes sure the verified archive of k is in the download cache and returns its path relative to
// the managed root.
func (o InstallOptions) ensureArchive(ctx context.Context, root *os.Root, k PlannedPackage) (string, error) {
	rel := archiveRel(k)
	if err := checkNoLinks(root, rel); err != nil {
		return "", err
	}
	if o.Offline {
		if s256, _, _, err := hashFile(root, rel); err != nil || s256 != k.SHA256 {
			return "", prereq("offline and %s not downloaded", k.Path)
		}
	} else if err := download.Fetch(ctx, o.Client, download.Request{URL: k.URL, SHA256: k.SHA256, MaxBytes: k.Size,
		Dest: filepath.Join(o.managedRoot(), rel), Root: o.managedRoot(), AllowedHosts: sdkHosts}); err != nil {
		// Fetch confines Dest to the managed root and refuses a symlinked cache directory itself.
		return "", err
	}
	s256, s1, size, err := hashFile(root, rel)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "read downloaded archive of "+k.Path, err)
	}
	if s256 != k.SHA256 || s1 != k.SHA1 || size != k.Size {
		_ = root.Remove(rel)
		return "", prereq("sha1 or size mismatch for the downloaded archive of %s: sha1 %s, want %s", k.Path, s1, k.SHA1)
	}
	return rel, nil
}

func (o InstallOptions) installPackage(ctx context.Context, root *os.Root, k PlannedPackage) error {
	archive, err := o.ensureArchive(ctx, root, k)
	if err != nil {
		return err
	}
	if err := checkNoLinks(root, stagingDir); err != nil {
		return err
	}
	if err := root.MkdirAll(stagingDir, 0o700); err != nil {
		return errcode.Wrap(errcode.DriverError, "create the staging directory", err)
	}
	stage := tempName(stagingDir, "pkg-")
	if err := root.Mkdir(stage, 0o700); err != nil {
		return errcode.Wrap(errcode.DriverError, "create a staging directory", err)
	}
	defer func() { _ = root.RemoveAll(stage) }()
	lim := defaultExtractLimits
	if o.limits != nil {
		lim = *o.limits
	}
	top, err := extractArchive(ctx, root, archive, stage, lim)
	if err != nil {
		return err
	}
	unpacked := filepath.Join(stage, top)
	pkgXML, err := packageXML(k)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(root, filepath.Join(unpacked, "package.xml"), []byte(pkgXML), 0o644); err != nil {
		return err
	}
	final := filepath.FromSlash(k.Dir)
	// Never remove or replace through a symlink: the directory and every parent must be Fahis's own.
	if err := checkNoLinks(root, final); err != nil {
		return err
	}
	// A directory without a matching marker is a partial or stale install: remove it and redo it.
	if err := root.RemoveAll(final); err != nil {
		return errcode.Wrap(errcode.DriverError, "remove the incomplete install of "+k.Path, err)
	}
	if err := root.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return errcode.Wrap(errcode.DriverError, "create the install parent directory", err)
	}
	if err := root.Rename(unpacked, final); err != nil {
		return errcode.Wrap(errcode.DriverError, "move "+k.Path+" into place", err)
	}
	if err := o.verifyPackage(ctx, root, k, final); err != nil {
		_ = root.RemoveAll(final)
		return err
	}
	m, _ := json.MarshalIndent(installMarker{Path: k.Path, Revision: k.Revision, SHA256: k.SHA256, InstalledAt: o.now().Format(time.RFC3339)}, "", "  ")
	if err := writeFileAtomic(root, filepath.Join(final, markerName), append(m, '\n'), 0o644); err != nil {
		_ = root.RemoveAll(final)
		return err
	}
	return nil
}

// extractArchive unpacks the cached archive at rel into the staging directory stage, both inside root, through a
// root opened on stage. The stage root is closed before the caller renames out of it.
func extractArchive(ctx context.Context, root *os.Root, rel, stage string, lim extractLimits) (string, error) {
	f, err := root.Open(rel)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "open the downloaded archive", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "inspect the downloaded archive", err)
	}
	dst, err := root.OpenRoot(stage)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "open the staging directory", err)
	}
	defer dst.Close()
	return extractZip(ctx, f, info.Size(), dst, lim)
}

// verifyPackage runs the one harmless executable check each package has (no adb command beyond "version").
func (o InstallOptions) verifyPackage(ctx context.Context, root *os.Root, k PlannedPackage, dir string) error {
	exe := ""
	var args []string
	switch k.Path {
	case "platform-tools":
		exe, args = "adb", []string{"version"}
	case "emulator":
		exe, args = "emulator", []string{"-version"}
	default:
		if k.ABI != "" {
			if _, err := root.Stat(filepath.Join(dir, "system.img")); err != nil {
				return errcode.Wrap(errcode.PrerequisiteMissing, "the system image has no system.img", err)
			}
		}
		return nil
	}
	if o.goos() == "windows" {
		exe += ".exe"
	}
	cctx, cancel := context.WithTimeout(ctx, verifyTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, filepath.Join(o.managedRoot(), dir, exe), args...).CombinedOutput()
	if err != nil {
		return errcode.Wrap(errcode.DriverError, fmt.Sprintf("installed %s failed its check (%s %s): %s", k.Path, exe, strings.Join(args, " "), strings.TrimSpace(string(out))), err)
	}
	return nil
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func packageXML(k PlannedPackage) (string, error) {
	rev, err := ParseRevision(k.Revision)
	if err != nil {
		return "", errcode.Wrap(errcode.InvalidInput, "revision of "+k.Path, err)
	}
	details := `<type-details xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="ns5:genericDetailsType"/>`
	display := "Android SDK Platform-Tools"
	if k.Path == "emulator" {
		display = "Android Emulator"
	}
	if k.ABI != "" {
		parts := strings.Split(k.Path, ";")
		tagDisplay := "Google APIs"
		if parts[2] == "android-tv" {
			tagDisplay = "Android TV"
		}
		api := strings.TrimPrefix(parts[1], "android-")
		details = fmt.Sprintf(`<type-details xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:type="ns16:sysImgDetailsType">
            <api-level>%s</api-level>
            <tag>
                <id>%s</id>
                <display>%s</display>
            </tag>
            <vendor>
                <id>google</id>
                <display>Google Inc.</display>
            </vendor>
            <abi>%s</abi>
        </type-details>`, api, parts[2], tagDisplay, k.ABI)
		display = tagDisplay + " " + k.ABI + " System Image"
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<ns2:repository xmlns:ns2="http://schemas.android.com/repository/android/common/02" xmlns:ns5="http://schemas.android.com/repository/android/generic/02" xmlns:ns16="http://schemas.android.com/sdk/android/repo/sys-img2/03">
    <localPackage path=%q obsolete="false">
        %s
        <revision>
            <major>%d</major>
            <minor>%d</minor>
            <micro>%d</micro>
        </revision>
        <display-name>%s</display-name>
        <uses-license ref="%s"/>
    </localPackage>
</ns2:repository>
`, k.Path, details, rev.Major, rev.Minor, rev.Micro, display, xmlEscape(k.License)), nil
}
