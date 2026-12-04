package buildinfo

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Lock is the parsed drivers.lock.json release manifest (SPEC §5.1).
type Lock struct {
	SchemaVersion  int         `json:"schemaVersion"`
	UnicodeVersion string      `json:"unicodeVersion"`
	Components     []Component `json:"components"`
	AndroidSDK     *AndroidSDK `json:"androidSdk,omitempty"`
}

// Component describes a single pinned driver or runtime dependency.
type Component struct {
	Name              string        `json:"name"`
	Version           string        `json:"version"`
	Artifact          string        `json:"artifact"`
	Source            string        `json:"source"`
	URL               string        `json:"url"`
	SHA256            string        `json:"sha256"`
	Size              int64         `json:"size"`
	SigningCertSHA256 string        `json:"signingCertSha256,omitempty"`
	License           string        `json:"license"`
	Policy            string        `json:"policy"`
	HostCompat        []string      `json:"hostCompat"`
	DeviceCompat      DeviceCompat  `json:"deviceCompat"`
	AdapterRevision   int           `json:"adapterRevision"`
	Qualification     Qualification `json:"qualification"`
	HostProbe         *HostProbe    `json:"hostProbe,omitempty"`
}

// HostProbe is how Fahis checks a host-installed tool it never downloads (SPEC §5.1): each executable is run
// with Args and its version must equal Accepted. An empty Accepted means no version is qualified yet.
type HostProbe struct {
	Executables []string `json:"executables"`
	Args        []string `json:"args"`
	Accepted    string   `json:"accepted"`
}

// DeviceCompat records target device compatibility bounds.
type DeviceCompat struct {
	MinAPI int `json:"minApi"`
}

// Qualification records the qualification status and evidence for a component.
type Qualification struct {
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

// LoadLock decodes a drivers.lock.json payload strictly and validates it.
func LoadLock(b []byte) (Lock, error) {
	var l Lock
	if err := strictjson.Decode(b, &l, strictjson.Options{}); err != nil {
		return Lock{}, err
	}
	if err := l.Validate(); err != nil {
		return Lock{}, err
	}
	return l, nil
}

// Component looks up a locked component by exact name.
func (l Lock) Component(name string) (Component, bool) {
	for _, c := range l.Components {
		if c.Name == name {
			return c, true
		}
	}
	return Component{}, false
}

// Validate checks that every component in l satisfies SPEC §5.1 pinning rules.
func (l Lock) Validate() error {
	if l.SchemaVersion != 1 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported lock schemaVersion %d", l.SchemaVersion))
	}
	if len(l.Components) == 0 {
		return errcode.New(errcode.InvalidInput, "lock must contain at least one component")
	}
	for i, c := range l.Components {
		if err := validateComponent(c); err != nil {
			return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("component[%d] (%s)", i, c.Name), err)
		}
	}
	if l.AndroidSDK != nil {
		if err := l.AndroidSDK.Validate(); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "androidSdk", err)
		}
	}
	return nil
}

func validateComponent(c Component) error {
	if strings.TrimSpace(c.Name) == "" {
		return errcode.New(errcode.InvalidInput, "name is required")
	}
	if strings.TrimSpace(c.Version) == "" {
		return errcode.New(errcode.InvalidInput, "version is required")
	}
	if strings.EqualFold(strings.TrimSpace(c.Version), "latest") {
		return errcode.New(errcode.InvalidInput, "version cannot be latest")
	}
	if strings.ContainsAny(c.Version, "^~*<> xX") {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("version %q contains range characters", c.Version))
	}
	if err := ValidPathComponent(c.Version); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "version", err)
	}
	if c.Policy == "host_installed_only" {
		return validateHostInstalled(c)
	}
	if c.HostProbe != nil {
		return errcode.New(errcode.InvalidInput, "hostProbe is only allowed for host_installed_only components")
	}
	if c.Artifact != "" {
		if err := ValidPathComponent(c.Artifact); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "artifact", err)
		}
	}
	u, err := url.Parse(c.URL)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("url %q must be a valid https URL", c.URL))
	}
	if !isLowerHex64(c.SHA256) {
		return errcode.New(errcode.InvalidInput, "sha256 must be 64 lowercase hex characters")
	}
	if c.Size <= 0 {
		return errcode.New(errcode.InvalidInput, "size must be positive")
	}
	switch c.Policy {
	case "redistributable", "download_by_user", "host_installed_only":
	default:
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid policy %q", c.Policy))
	}
	if strings.TrimSpace(c.License) == "" {
		return errcode.New(errcode.InvalidInput, "license is required")
	}
	return nil
}

// ValidPathComponent reports whether s is safe to use as one cache path component on every supported OS:
// non-empty, not "." or "..", no '/', '\\', ':', NUL or other control characters, no trailing dot or space,
// and not a Windows reserved device name (CON, PRN, AUX, NUL, COM0-9, LPT0-9, with or without extension).
// It is checked on every OS so a lock that is safe on one host is safe on all of them.
func ValidPathComponent(s string) error {
	if s == "" {
		return errcode.New(errcode.InvalidInput, "path component is empty")
	}
	if s == "." || s == ".." {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q is a dot component", s))
	}
	if len(s) > 255 {
		return errcode.New(errcode.InvalidInput, "path component exceeds 255 bytes")
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch < 0x20 || ch == 0x7f {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q contains a control character", s))
		}
		switch ch {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q contains %q", s, ch))
		}
	}
	if last := s[len(s)-1]; last == '.' || last == ' ' {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q ends in a dot or space", s))
	}
	stem := strings.ToUpper(s)
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	stem = strings.TrimRight(stem, " ")
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q is a Windows reserved name", s))
	}
	if len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) {
		if d := stem[3]; d >= '0' && d <= '9' {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("path component %q is a Windows reserved name", s))
		}
	}
	return nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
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

// validateHostInstalled checks a component Fahis never downloads: no artifact, url, sha256 or size, a source page,
// a license and a host probe.
func validateHostInstalled(c Component) error {
	if c.Artifact != "" {
		return errcode.New(errcode.InvalidInput, "host_installed_only component must not have artifact")
	}
	if c.URL != "" {
		return errcode.New(errcode.InvalidInput, "host_installed_only component must not have url")
	}
	if c.SHA256 != "" {
		return errcode.New(errcode.InvalidInput, "host_installed_only component must not have sha256")
	}
	if c.Size != 0 {
		return errcode.New(errcode.InvalidInput, "host_installed_only component must not have size")
	}
	u, err := url.Parse(c.Source)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("source %q must be a valid https URL", c.Source))
	}
	if strings.TrimSpace(c.License) == "" {
		return errcode.New(errcode.InvalidInput, "license is required")
	}
	p := c.HostProbe
	if p == nil {
		return errcode.New(errcode.InvalidInput, "host_installed_only component requires hostProbe")
	}
	if len(p.Executables) < 1 || len(p.Executables) > 8 {
		return errcode.New(errcode.InvalidInput, "hostProbe executables must have 1-8 items")
	}
	for _, e := range p.Executables {
		if err := ValidPathComponent(e); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "hostProbe executable", err)
		}
		if strings.Contains(e, ".") {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("hostProbe executable %q must be a bare tool name without a dot", e))
		}
	}
	if len(p.Args) < 1 || len(p.Args) > 4 {
		return errcode.New(errcode.InvalidInput, "hostProbe args must have 1-4 items")
	}
	for _, a := range p.Args {
		if a == "" {
			return errcode.New(errcode.InvalidInput, "hostProbe arg is empty")
		}
		for i := 0; i < len(a); i++ {
			if a[i] < 0x20 || a[i] == 0x7f {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("hostProbe arg %q contains a control character", a))
			}
		}
	}
	if p.Accepted != "" && strings.ContainsAny(p.Accepted, "^~*<> xX") {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("hostProbe accepted %q contains range characters", p.Accepted))
	}
	return nil
}
