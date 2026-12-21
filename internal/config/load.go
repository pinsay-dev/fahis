package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const projectFileName = "fahis.config.json"

// maxConfigBytes is the largest configuration file read (strictjson's default limit).
const maxConfigBytes = 1 << 20

// Options controls configuration discovery, environment lookup, and CLI overrides.
type Options struct {
	ExplicitPath string              // --config; disables discovery
	WorkDir      string              // start of discovery
	Env          func(string) string // os.Getenv in production
	Flags        Overrides           // explicit CLI flags (only Language for now)
}

// Overrides carries explicit CLI flag overrides.
type Overrides struct {
	Language string
}

// Loaded holds the resolved configuration and the paths that produced it.
type Loaded struct {
	Config      Config
	ProjectPath string // "" when none
	HomePath    string // "" when none
	Home        string // resolved FAHIS_HOME
}

// Load resolves, merges, and validates configuration using SPEC §6 precedence:
// Defaults -> $FAHIS_HOME/config.json -> project file -> env -> Flags.
func Load(opts Options) (Loaded, error) {
	env := opts.Env
	if env == nil {
		env = os.Getenv
	}

	home, err := resolveHome(env)
	if err != nil {
		return Loaded{}, err
	}

	loaded := Loaded{Home: home}

	baseBytes, err := json.Marshal(Defaults())
	if err != nil {
		return Loaded{}, errcode.Wrap(errcode.InvalidInput, "marshal defaults", err)
	}
	merged := map[string]json.RawMessage{}
	if err := json.Unmarshal(baseBytes, &merged); err != nil {
		return Loaded{}, errcode.Wrap(errcode.InvalidInput, "unmarshal defaults", err)
	}

	var artifactsDirBase, baselinesDirBase string
	workerBase := map[string]string{}
	targetBase := map[string]string{}

	applyFile := func(path string) error {
		data, err := readConfigFile(path)
		if err != nil {
			return err
		}
		var check Config
		if err := strictjson.Decode(data, &check, strictjson.Options{}); err != nil {
			return err
		}
		var layer map[string]json.RawMessage
		if err := json.Unmarshal(data, &layer); err != nil {
			return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("decode config layer %s", path), err)
		}
		dir := filepath.Dir(path)
		if err := mergeLayer(merged, layer, dir, &artifactsDirBase, &baselinesDirBase, workerBase, targetBase); err != nil {
			return err
		}
		return nil
	}

	homePath := filepath.Join(home, "config.json")
	if info, err := os.Stat(homePath); err == nil && !info.IsDir() {
		if err := applyFile(homePath); err != nil {
			return Loaded{}, err
		}
		loaded.HomePath = homePath
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Loaded{}, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("stat home config %s", homePath), err)
	}

	explicit := opts.ExplicitPath
	if explicit == "" {
		explicit = env("FAHIS_CONFIG")
	}
	if explicit != "" {
		if err := applyFile(explicit); err != nil {
			return Loaded{}, err
		}
		loaded.ProjectPath = explicit
	} else {
		workDir := opts.WorkDir
		if workDir == "" {
			wd, err := os.Getwd()
			if err != nil {
				return Loaded{}, errcode.Wrap(errcode.InvalidInput, "resolve working directory", err)
			}
			workDir = wd
		}
		projectPath, err := discoverProjectConfig(workDir)
		if err != nil {
			return Loaded{}, err
		}
		if projectPath != "" {
			if err := applyFile(projectPath); err != nil {
				return Loaded{}, err
			}
			loaded.ProjectPath = projectPath
		}
	}

	mergedBytes, err := json.Marshal(merged)
	if err != nil {
		return Loaded{}, errcode.Wrap(errcode.InvalidInput, "marshal merged config", err)
	}
	var cfg Config
	if err := strictjson.Decode(mergedBytes, &cfg, strictjson.Options{}); err != nil {
		return Loaded{}, err
	}

	cfg.ArtifactsDir = resolveRelative(artifactsDirBase, cfg.ArtifactsDir)
	cfg.BaselinesDir = resolveRelative(baselinesDirBase, cfg.BaselinesDir)
	for name, w := range cfg.Workers {
		base := workerBase[name]
		w.CAFile = resolveRelative(base, w.CAFile)
		w.CertFile = resolveRelative(base, w.CertFile)
		w.KeyFile = resolveRelative(base, w.KeyFile)
		cfg.Workers[name] = w
	}

	for name, t := range cfg.Targets {
		if t.TestingBot != nil {
			t.TestingBot.AppFile = resolveRelative(targetBase[name], t.TestingBot.AppFile)
		}
		t.InitScript = resolveRelative(targetBase[name], t.InitScript)
		cfg.Targets[name] = t
	}

	if lang := env("FAHIS_LANG"); lang != "" {
		cfg.Language = lang
	}
	if opts.Flags.Language != "" {
		cfg.Language = opts.Flags.Language
	}

	if err := cfg.Validate(); err != nil {
		return Loaded{}, err
	}
	loaded.Config = cfg
	return loaded, nil
}

func resolveHome(env func(string) string) (string, error) {
	if h := env("FAHIS_HOME"); h != "" {
		return filepath.Clean(h), nil
	}
	if h := env("HOME"); h != "" {
		return filepath.Join(h, ".fahis"), nil
	}
	uh, err := os.UserHomeDir()
	if err != nil {
		return "", errcode.Wrap(errcode.InvalidInput, "resolve FAHIS_HOME", err)
	}
	return filepath.Join(uh, ".fahis"), nil
}

func discoverProjectConfig(workDir string) (string, error) {
	dir := filepath.Clean(workDir)
	for {
		candidate := filepath.Join(dir, projectFileName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("stat %s", candidate), err)
		}

		// Stop after the directory containing .git (file or dir).
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return "", nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

func mergeLayer(
	dst, src map[string]json.RawMessage,
	dir string,
	artifactsDirBase, baselinesDirBase *string,
	workerBase, targetBase map[string]string,
) error {
	for k, raw := range src {
		switch k {
		case "timeouts", "resources", "privacy", "targets", "workers":
			mergedObj, err := mergeJSONObject(dst[k], raw)
			if err != nil {
				return err
			}
			dst[k] = mergedObj
			if k == "targets" {
				trimmed := bytes.TrimSpace(raw)
				if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
					var ts map[string]json.RawMessage
					if err := json.Unmarshal(trimmed, &ts); err != nil {
						return errcode.Wrap(errcode.InvalidInput, "decode targets layer", err)
					}
					for name := range ts {
						targetBase[name] = dir
					}
				}
			}
			if k == "workers" {
				trimmed := bytes.TrimSpace(raw)
				if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
					var ws map[string]json.RawMessage
					if err := json.Unmarshal(trimmed, &ws); err != nil {
						return errcode.Wrap(errcode.InvalidInput, "decode workers layer", err)
					}
					for name := range ws {
						workerBase[name] = dir
					}
				}
			}
		default:
			dst[k] = raw
			switch k {
			case "artifactsDir":
				*artifactsDirBase = dir
			case "baselinesDir":
				*baselinesDirBase = dir
			}
		}
	}
	return nil
}

func mergeJSONObject(base, overlay json.RawMessage) (json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	if b := bytes.TrimSpace(base); len(b) > 0 && !bytes.Equal(b, []byte("null")) {
		if err := json.Unmarshal(b, &out); err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, "merge base object", err)
		}
	}
	if o := bytes.TrimSpace(overlay); len(o) > 0 && !bytes.Equal(o, []byte("null")) {
		var over map[string]json.RawMessage
		if err := json.Unmarshal(o, &over); err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, "merge overlay object", err)
		}
		for k, v := range over {
			out[k] = v
		}
	}
	res, err := json.Marshal(out)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "marshal merged object", err)
	}
	return res, nil
}

func resolveRelative(base, p string) string {
	if base == "" || p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

// readConfigFile reads a configuration file of at most maxConfigBytes. The path must name a regular file before
// opening (symlinks followed), and the opened file must be that same regular file, so a FIFO or device is rejected
// without blocking.
func readConfigFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("read config %s", path), err)
	}
	if !info.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("config %s is not a regular file", path))
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("read config %s", path), err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("read config %s", path), err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("config %s changed while opening", path))
	}
	return readBounded(f, path)
}

// readBounded reads at most maxConfigBytes+1 bytes from r; more than maxConfigBytes is the strict JSON size error.
func readBounded(r io.Reader, path string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxConfigBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("read config %s", path), err)
	}
	if len(data) > maxConfigBytes {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("JSON exceeds %d bytes", maxConfigBytes))
	}
	return data, nil
}
