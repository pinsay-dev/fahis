package doctor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// maxManifestBytes bounds one repository manifest (the real ones are under 0.5 MiB).
const maxManifestBytes = 16 << 20

// Revision is a package revision as major.minor.micro.
type Revision struct{ Major, Minor, Micro int }

// ParseRevision parses "major[.minor[.micro]]"; missing parts are zero.
func ParseRevision(s string) (Revision, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) == 0 || len(parts) > 3 {
		return Revision{}, fmt.Errorf("invalid revision %q", s)
	}
	var v [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Revision{}, fmt.Errorf("invalid revision %q", s)
		}
		v[i] = n
	}
	return Revision{v[0], v[1], v[2]}, nil
}

// RemoteArchive is one complete archive of a remote package. URL is exactly as written in the manifest
// (relative to the manifest URL).
type RemoteArchive struct {
	HostOS   string
	HostArch string
	Size     int64
	SHA1     string
	URL      string
}

// RemotePackage is one remotePackage element.
type RemotePackage struct {
	Path     string
	Revision Revision
	Channel  string
	License  string
	Archives []RemoteArchive
}

// Repository is a parsed Google repository manifest.
type Repository struct {
	Licenses map[string]string // id -> exact text
	Packages []RemotePackage
}

// LicenseHash is the SHA-256 (lowercase hex) of the exact UTF-8 licence text.
func LicenseHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Parser limits: they bound CPU and memory independently of the byte limit.
const (
	maxManifestDepth  = 32
	maxManifestTokens = 2_000_000
)

// knownPaths is the fixed set of element paths (below the root) the parser reads, with the intermediate elements
// that lead to them. Everything else is an unknown subtree and is only counted and checked, never interpreted.
var knownPaths = map[string]bool{
	"license":                                          true,
	"remotePackage":                                    true,
	"remotePackage/uses-license":                       true,
	"remotePackage/channelRef":                         true,
	"remotePackage/revision":                           true,
	"remotePackage/revision/major":                     true,
	"remotePackage/revision/minor":                     true,
	"remotePackage/revision/micro":                     true,
	"remotePackage/archives":                           true,
	"remotePackage/archives/archive":                   true,
	"remotePackage/archives/archive/host-os":           true,
	"remotePackage/archives/archive/host-arch":         true,
	"remotePackage/archives/archive/complete":          true,
	"remotePackage/archives/archive/complete/size":     true,
	"remotePackage/archives/archive/complete/checksum": true,
	"remotePackage/archives/archive/complete/url":      true,
}

// frame is one open element below the root: known elements carry their path from the root's children.
type frame struct {
	known bool
	rel   string
}

// ParseRepository is ParseRepositoryContext without cancellation.
func ParseRepository(r io.Reader, wantNS string) (*Repository, error) {
	return ParseRepositoryContext(context.Background(), r, wantNS)
}

// ParseRepositoryContext reads a repository manifest with a token decoder. It rejects documents over 16 MiB, more
// than maxManifestDepth levels or maxManifestTokens tokens, any DTD or other directive, a second or misnamed root,
// and a root outside the namespace wantNS (the root must be sdk-sys-img for a sys-img namespace, sdk-repository
// otherwise). Unknown elements, and elements in a foreign namespace, are ignored. A duplicate licence id or a
// duplicate package path and revision is INVALID_INPUT.
func ParseRepositoryContext(ctx context.Context, r io.Reader, wantNS string) (*Repository, error) {
	dec := xml.NewDecoder(io.LimitReader(r, maxManifestBytes+1))
	dec.Strict = true
	dec.Entity = nil

	wantRoot := "sdk-repository"
	if strings.Contains(wantNS, "sys-img") {
		wantRoot = "sdk-sys-img"
	}
	repo := &Repository{Licenses: map[string]string{}}
	var (
		stack    []frame // open elements below the root
		depth    int     // open elements including the root
		rootSeen bool
		tokens   int
		text     strings.Builder
		pkg      *RemotePackage
		arch     *RemoteArchive
		licID    string
		rev      [3]string
		pkgSeen  = map[string]bool{}
	)
	tooBig := func() error {
		return errcode.New(errcode.ResourceLimit, "Android repository manifest exceeds 16 MiB")
	}
	oneRoot := func() error {
		return errcode.New(errcode.InvalidInput, "repository manifest must have one root element")
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if dec.InputOffset() > maxManifestBytes {
				return nil, tooBig()
			}
			return nil, errcode.Wrap(errcode.PrerequisiteMissing, "Android repository manifest is not valid XML", err)
		}
		if dec.InputOffset() > maxManifestBytes {
			return nil, tooBig()
		}
		tokens++
		if tokens > maxManifestTokens {
			return nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("repository manifest exceeds %d tokens", maxManifestTokens))
		}
		if tokens%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, errcode.New(errcode.PrerequisiteMissing, "Android repository manifest contains a DTD or directive")
		case xml.StartElement:
			if depth == 0 {
				if rootSeen {
					return nil, oneRoot()
				}
				if t.Name.Space != wantNS {
					return nil, errcode.New(errcode.PrerequisiteMissing, "Android repository schema changed: "+t.Name.Space)
				}
				if t.Name.Local != wantRoot {
					return nil, errcode.New(errcode.InvalidInput, "repository manifest must have one root element")
				}
				rootSeen = true
				depth = 1
				continue
			}
			if depth+1 > maxManifestDepth {
				return nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("repository manifest exceeds depth %d", maxManifestDepth))
			}
			depth++
			f := frame{}
			if t.Name.Space == "" || t.Name.Space == wantNS {
				parent, parentKnown := "", true
				if len(stack) > 0 {
					parent, parentKnown = stack[len(stack)-1].rel, stack[len(stack)-1].known
				}
				if parentKnown {
					rel := t.Name.Local
					if parent != "" {
						rel = parent + "/" + rel
					}
					if knownPaths[rel] {
						f = frame{known: true, rel: rel}
					}
				}
			}
			stack = append(stack, f)
			if !f.known {
				continue
			}
			text.Reset()
			switch f.rel {
			case "license":
				licID = attr(t, "id", wantNS)
			case "remotePackage":
				pkg = &RemotePackage{Path: attr(t, "path", wantNS)}
			case "remotePackage/uses-license":
				if pkg != nil {
					pkg.License = attr(t, "ref", wantNS)
				}
			case "remotePackage/channelRef":
				if pkg != nil {
					pkg.Channel = attr(t, "ref", wantNS)
				}
			case "remotePackage/revision":
				rev = [3]string{}
			case "remotePackage/archives/archive":
				arch = &RemoteArchive{}
			}
		case xml.CharData:
			if depth == 0 {
				if len(strings.TrimSpace(string(t))) > 0 {
					return nil, oneRoot()
				}
				continue
			}
			if depth > 1 && stack[len(stack)-1].known {
				text.Write(t)
			}
		case xml.EndElement:
			if depth == 1 {
				depth = 0
				continue
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			depth--
			if !f.known {
				continue
			}
			val := text.String()
			switch f.rel {
			case "license":
				if licID != "" {
					if _, dup := repo.Licenses[licID]; dup {
						return nil, errcode.New(errcode.InvalidInput, "duplicate license "+licID)
					}
					repo.Licenses[licID] = val
				}
				licID = ""
			case "remotePackage":
				if pkg != nil {
					key := pkg.Path + " " + fmt.Sprintf("%d.%d.%d", pkg.Revision.Major, pkg.Revision.Minor, pkg.Revision.Micro)
					if pkgSeen[key] {
						return nil, errcode.New(errcode.InvalidInput, "duplicate package "+key)
					}
					pkgSeen[key] = true
					repo.Packages = append(repo.Packages, *pkg)
				}
				pkg = nil
			case "remotePackage/revision/major":
				rev[0] = strings.TrimSpace(val)
			case "remotePackage/revision/minor":
				rev[1] = strings.TrimSpace(val)
			case "remotePackage/revision/micro":
				rev[2] = strings.TrimSpace(val)
			case "remotePackage/revision":
				if pkg != nil {
					var v [3]int
					for i, s := range rev {
						if s == "" {
							continue
						}
						n, err := strconv.Atoi(s)
						if err != nil || n < 0 {
							return nil, errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("Android repository package %q has an invalid revision", pkg.Path))
						}
						v[i] = n
					}
					pkg.Revision = Revision{v[0], v[1], v[2]}
				}
			case "remotePackage/archives/archive/complete/size":
				if arch != nil {
					n, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
					if err != nil || n < 0 {
						return nil, errcode.New(errcode.PrerequisiteMissing, "Android repository archive has an invalid size")
					}
					arch.Size = n
				}
			case "remotePackage/archives/archive/complete/checksum":
				if arch != nil {
					arch.SHA1 = strings.ToLower(strings.TrimSpace(val))
				}
			case "remotePackage/archives/archive/complete/url":
				if arch != nil {
					arch.URL = strings.TrimSpace(val)
				}
			case "remotePackage/archives/archive/host-os":
				if arch != nil {
					arch.HostOS = strings.TrimSpace(val)
				}
			case "remotePackage/archives/archive/host-arch":
				if arch != nil {
					arch.HostArch = strings.TrimSpace(val)
				}
			case "remotePackage/archives/archive":
				if pkg != nil && arch != nil && arch.URL != "" {
					pkg.Archives = append(pkg.Archives, *arch)
				}
				arch = nil
			}
			text.Reset()
		}
	}
	if !rootSeen || depth != 0 {
		return nil, errcode.New(errcode.PrerequisiteMissing, "Android repository manifest is empty or truncated")
	}
	return repo, nil
}

// attr returns the attribute local when it has no namespace or is in the root's namespace.
func attr(t xml.StartElement, local, rootNS string) string {
	for _, a := range t.Attr {
		if a.Name.Local == local && (a.Name.Space == "" || a.Name.Space == rootNS) {
			return a.Value
		}
	}
	return ""
}

// find returns the remote packages with the given path.
func (r *Repository) find(path string) []RemotePackage {
	var out []RemotePackage
	for _, p := range r.Packages {
		if p.Path == path {
			out = append(out, p)
		}
	}
	return out
}
