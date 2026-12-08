package testingbot

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Shell runs the adb commands of android.Driver on a TestingBot device through its Appium session (PLAN D4).
// It implements android.Runner. Path and serial arguments are ignored: one Shell drives one session.
type Shell struct {
	Hub *android.UIA2 // remote mode, session created

	once    sync.Once
	info    deviceInfo // mobile: deviceInfo, read once
	infoErr error
}

type deviceInfo struct {
	Locale          string `json:"locale"`
	APIVersion      string `json:"apiVersion"`
	Model           string `json:"model"`
	Manufacturer    string `json:"manufacturer"`
	PlatformVersion string `json:"platformVersion"`
}

var _ android.Runner = (*Shell)(nil)

var pkgRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

// DeviceInfo returns the cached mobile: deviceInfo (model, locale, API level) for reports.
func (s *Shell) DeviceInfo(ctx context.Context) (model, manufacturer, apiVersion string, err error) {
	info, err := s.deviceInfo(ctx)
	if err != nil {
		return "", "", "", err
	}
	return info.Model, info.Manufacturer, info.APIVersion, nil
}

func (s *Shell) deviceInfo(ctx context.Context) (deviceInfo, error) {
	s.once.Do(func() {
		s.infoErr = s.Hub.Execute(ctx, "mobile: deviceInfo", nil, &s.info, false)
	})
	return s.info, s.infoErr
}

// Run implements android.Runner.
func (s *Shell) Run(ctx context.Context, _ string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	if len(args) < 3 || args[0] != "-s" {
		return nil, nil, unsupported("adb")
	}
	if args[2] != "shell" || len(args) != 4 || stdin != nil {
		return nil, nil, unsupported(args[2])
	}
	words, ok := splitShellWords(args[3])
	if !ok {
		return nil, nil, unsupported(describe(nil))
	}
	out, handled, err := s.dispatch(ctx, words)
	if !handled {
		return nil, nil, unsupported(describe(words))
	}
	return out, nil, err
}

func (s *Shell) dispatch(ctx context.Context, w []string) (out []byte, handled bool, err error) {
	n := len(w)
	switch {
	case n == 3 && w[0] == "dumpsys" && w[1] == "window" && (w[2] == "windows" || w[2] == "displays" || w[2] == "InputMethod"):
		out, err = s.shell(ctx, "dumpsys", w[1:], false)
		return out, true, err
	case n == 2 && w[0] == "getprop":
		switch w[1] {
		case "persist.sys.locale", "ro.product.locale":
			info, err := s.deviceInfo(ctx)
			if err != nil {
				return nil, true, err
			}
			if info.Locale == "" {
				return []byte(""), true, nil
			}
			return []byte(strings.ReplaceAll(info.Locale, "_", "-") + "\n"), true, nil
		case "ro.build.version.sdk":
			info, err := s.deviceInfo(ctx)
			if err != nil {
				return nil, true, err
			}
			return []byte(info.APIVersion + "\n"), true, nil
		case "ro.build.characteristics":
			return []byte("phone\n"), true, nil
		}
	case n == 6 && w[0] == "monkey" && w[1] == "-p" && isPkg(w[2]) && w[3] == "-c" && w[4] == "android.intent.category.LAUNCHER" && w[5] == "1":
		if err := s.Hub.Execute(ctx, "mobile: activateApp", map[string]any{"appId": w[2]}, nil, true); err != nil {
			return nil, true, err
		}
		return []byte("Events injected: 1\n"), true, nil
	case n == 3 && w[0] == "am" && w[1] == "force-stop" && isPkg(w[2]):
		if err := s.Hub.Execute(ctx, "mobile: terminateApp", map[string]any{"appId": w[2]}, nil, true); err != nil {
			return nil, true, err
		}
		return []byte(""), true, nil
	case n == 3 && w[0] == "pm" && w[1] == "clear" && isPkg(w[2]):
		out, err = s.shell(ctx, "pm", []string{"clear", w[2]}, true)
		if e, ok := errcode.As(err); ok && e.Code == errcode.InvalidInput && strings.Contains(e.Message, "is not allowed") {
			if err := s.Hub.Execute(ctx, "mobile: clearApp", map[string]any{"appId": w[2]}, nil, true); err != nil {
				return nil, true, err
			}
			return []byte("Success\n"), true, nil
		}
		return out, true, err
	case n >= 2 && w[0] == "input":
		out, err = s.shell(ctx, "input", w[1:], true)
		return out, true, err
	case n == 8 && w[0] == "am" && w[1] == "start" && w[2] == "-W" && w[3] == "-a" && w[4] == "android.intent.action.VIEW" && w[5] == "-d" && isPkg(w[7]):
		arg := map[string]any{"url": w[6], "package": w[7], "waitForLaunch": true}
		if err := s.Hub.Execute(ctx, "mobile: deepLink", arg, nil, true); err != nil {
			msg := err.Error()
			if strings.Contains(msg, "unable to resolve Intent") || strings.Contains(msg, "Activity not started") {
				return []byte("Error: Activity not started, unable to resolve the link\n"), true, nil
			}
			return nil, true, err
		}
		return []byte(""), true, nil
	}
	return nil, false, nil
}

func (s *Shell) shell(ctx context.Context, command string, args []string, mutating bool) ([]byte, error) {
	var val string
	if err := s.Hub.Execute(ctx, "mobile: shell", map[string]any{"command": command, "args": args}, &val, mutating); err != nil {
		return nil, err
	}
	return []byte(val), nil
}

func isPkg(s string) bool { return pkgRE.MatchString(s) }

func unsupported(what string) error {
	return errcode.Wrap(errcode.UnsupportedCapability, fmt.Sprintf("%s is not available on TestingBot real devices", what), android.ErrNotStarted).
		WithOutcome(errcode.NotStarted)
}

// describe names a refused command by its first two words; it never includes a URL or text.
func describe(words []string) string {
	switch {
	case len(words) == 0:
		return "shell command"
	case len(words) == 1:
		return words[0]
	}
	return words[0] + " " + words[1]
}

// splitShellWords splits line like a POSIX shell for the quoting forms '…', "…" and backslash. ok is false when
// any of | ; & > < $ ` or a newline appears outside quotes, when $ or ` appears unescaped inside double quotes
// (the device shell would expand it), or when a quote or a trailing backslash is left open.
func splitShellWords(line string) (words []string, ok bool) {
	var cur strings.Builder
	inWord := false
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch c {
		case ' ', '\t':
			flush()
		case '\n', '|', ';', '&', '>', '<', '$', '`':
			return nil, false
		case '\\':
			if i+1 >= len(rs) {
				return nil, false
			}
			i++
			cur.WriteRune(rs[i])
			inWord = true
		case '\'':
			j := i + 1
			for j < len(rs) && rs[j] != '\'' {
				cur.WriteRune(rs[j])
				j++
			}
			if j >= len(rs) {
				return nil, false
			}
			i = j
			inWord = true
		case '"':
			j := i + 1
			for ; j < len(rs) && rs[j] != '"'; j++ {
				switch rs[j] {
				case '$', '`':
					return nil, false
				case '\\':
					if j+1 < len(rs) && (rs[j+1] == '"' || rs[j+1] == '\\' || rs[j+1] == '$' || rs[j+1] == '`') {
						j++
					}
				}
				cur.WriteRune(rs[j])
			}
			if j >= len(rs) {
				return nil, false
			}
			i = j
			inWord = true
		default:
			cur.WriteRune(c)
			inWord = true
		}
	}
	flush()
	return words, true
}
