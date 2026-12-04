package buildinfo

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// OfficialSDKHost is the only host the Android SDK repository manifests and archives may come from (SPEC §16.2).
const OfficialSDKHost = "dl.google.com"

// AndroidSDK is the locked Android SDK installer data (SPEC §16.2): the manifest URLs and schema namespaces, the
// exact packages with their archives, the licence text hashes, and the AVD the installer writes.
type AndroidSDK struct {
	RepositoryURL            string `json:"repositoryUrl"`
	SystemImageRepositoryURL string `json:"systemImageRepositoryUrl"`
	// TVSystemImageRepositoryURL is the manifest of the android-tv system images (optional with TVAVD).
	TVSystemImageRepositoryURL string            `json:"tvSystemImageRepositoryUrl,omitempty"`
	Namespaces                 SDKNamespaces     `json:"namespaces"`
	Packages                   []SDKPackage      `json:"packages"`
	Licenses                   map[string]string `json:"licenses"`
	AVD                        AVDSpec           `json:"avd"`
	// TVAVD is the Android TV AVD (doctor --fix --avd), optional.
	TVAVD *AVDSpec `json:"tvAvd,omitempty"`
}

// SDKNamespaces are the exact XML namespaces of the two repository manifests; any other namespace fails.
type SDKNamespaces struct {
	Repository string `json:"repository"`
	SysImg     string `json:"sysImg"`
}

// SDKPackage is one locked SDK package at one exact revision ("major[.minor[.micro]]").
type SDKPackage struct {
	Path     string       `json:"path"`
	Revision string       `json:"revision"`
	License  string       `json:"license"`
	Archives []SDKArchive `json:"archives"`
}

// SDKArchive is one locked archive. HostOS and HostArch use the repository vocabulary (macosx|linux|windows,
// aarch64|x64); empty means any. An empty SHA256 marks the archive unresolved: the installer refuses it.
type SDKArchive struct {
	HostOS   string `json:"hostOs"`
	HostArch string `json:"hostArch"`
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	SHA1     string `json:"sha1"`
	SHA256   string `json:"sha256"`
	// UnpackedSize is the sum of the uncompressed ZIP entry sizes, measured at qualification; it feeds the
	// install plan's disk estimate. Zero means unknown.
	UnpackedSize int64 `json:"unpackedSize,omitempty"`
}

// Qualified reports whether the archive carries a release-lock SHA-256.
func (a SDKArchive) Qualified() bool { return isLowerHex64(a.SHA256) }

// AVDSpec is the AVD the installer writes (SPEC §16.2).
type AVDSpec struct {
	Name            string `json:"name"`
	APILevel        int    `json:"apiLevel"`
	Tag             string `json:"tag"`
	Device          string `json:"device"`
	RAMMb           int    `json:"ramMb"`
	DataPartitionMb int    `json:"dataPartitionMb"`
	LCDWidth        int    `json:"lcdWidth"`
	LCDHeight       int    `json:"lcdHeight"`
	LCDDensity      int    `json:"lcdDensity"`
	WriterVersion   int    `json:"writerVersion"`
}

// Validate checks the locked Android SDK data.
func (s *AndroidSDK) Validate() error {
	for _, u := range []string{s.RepositoryURL, s.SystemImageRepositoryURL} {
		if err := officialURL(u); err != nil {
			return err
		}
	}
	if s.TVSystemImageRepositoryURL != "" {
		if err := officialURL(s.TVSystemImageRepositoryURL); err != nil {
			return err
		}
	}
	if (s.TVAVD != nil) != (s.TVSystemImageRepositoryURL != "") {
		return errcode.New(errcode.InvalidInput, "tvAvd and tvSystemImageRepositoryUrl must be set together")
	}
	if s.Namespaces.Repository == "" || s.Namespaces.SysImg == "" {
		return errcode.New(errcode.InvalidInput, "manifest namespaces are required")
	}
	if len(s.Packages) == 0 {
		return errcode.New(errcode.InvalidInput, "packages are required")
	}
	for _, p := range s.Packages {
		if strings.TrimSpace(p.Path) == "" || strings.TrimSpace(p.Revision) == "" || strings.TrimSpace(p.License) == "" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("package %q needs path, revision and license", p.Path))
		}
		if len(p.Archives) == 0 {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("package %q has no archives", p.Path))
		}
		for _, a := range p.Archives {
			if err := officialURL(a.URL); err != nil {
				return errcode.Wrap(errcode.InvalidInput, "package "+p.Path, err)
			}
			if a.Size <= 0 || !isLowerHex40(a.SHA1) {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("package %q archive %s needs size and sha1", p.Path, a.URL))
			}
			// An empty sha256 is legal (unresolved archive); anything else must be a real digest.
			if a.SHA256 != "" && !a.Qualified() {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("package %q archive %s: sha256 must be 64 lowercase hex characters or empty", p.Path, a.URL))
			}
		}
		if h, ok := s.Licenses[p.License]; !ok || !isLowerHex64(h) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("package %q: licence %q has no locked sha256", p.Path, p.License))
		}
	}
	if !s.AVD.valid() || (s.TVAVD != nil && !s.TVAVD.valid()) {
		return errcode.New(errcode.InvalidInput, "avd settings are incomplete or the name is not fahis-*")
	}
	return nil
}

func (a AVDSpec) valid() bool {
	return strings.HasPrefix(a.Name, "fahis-") && a.APILevel > 0 && a.Tag != "" &&
		a.RAMMb > 0 && a.DataPartitionMb > 0 && a.LCDWidth > 0 && a.LCDHeight > 0 &&
		a.LCDDensity > 0 && a.WriterVersion > 0
}

func officialURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Host, OfficialSDKHost) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("url %q must be https on %s", raw, OfficialSDKHost))
	}
	return nil
}

func isLowerHex40(s string) bool {
	if len(s) != 40 {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}
