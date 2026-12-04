package target

import (
	"context"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func plat(p string) config.Target {
	return config.Target{Platform: p, Device: "d", App: demoApp}
}

func codeOf(t *testing.T, err error) (errcode.Code, string) {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok {
		t.Fatalf("not an errcode error: %v", err)
	}
	return e.Code, e.Message
}

func TestDefaultTarget(t *testing.T) {
	cases := []struct {
		name    string
		targets map[string]config.Target
		want    string
		code    errcode.Code
		msg     string
	}{
		{"none", map[string]config.Target{"tv": plat("tvos")}, "", errcode.InvalidInput, "no android, android-tv or ios target is configured"},
		{"ios and tvos", map[string]config.Target{"tv": plat("tvos"), "phone": plat("ios")}, "phone", "", ""},
		{"android and ios", map[string]config.Target{"b": plat("ios"), "a": plat("android")}, "", errcode.InvalidInput, "several targets are configured, name one: a, b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := DefaultTarget(cfg(c.targets, demoApp), "name one")
			if c.code == "" {
				if err != nil || got != c.want {
					t.Fatalf("got %q %v", got, err)
				}
				return
			}
			code, msg := codeOf(t, err)
			if code != c.code || msg != c.msg {
				t.Fatalf("got %s %q", code, msg)
			}
		})
	}
}

func TestByPlatform(t *testing.T) {
	cases := []struct {
		name    string
		targets map[string]config.Target
		target  string
		noApple bool
		want    string
		got     string // the name the fake opener received
		code    errcode.Code
		msg     string
	}{
		{"android", map[string]config.Target{"t": plat("android")}, "t", false, "android", "t", "", ""},
		{"android-tv", map[string]config.Target{"t": plat("android-tv")}, "t", false, "android", "t", "", ""},
		{"ios", map[string]config.Target{"t": plat("ios")}, "t", false, "apple", "t", "", ""},
		{"ios without apple", map[string]config.Target{"t": plat("ios")}, "t", true, "", "", errcode.UnsupportedCapability, "platform ios is not supported yet"},
		{"tvos", map[string]config.Target{"t": plat("tvos")}, "t", false, "", "", errcode.UnsupportedCapability, "platform tvos is not supported yet"},
		{"tizen", map[string]config.Target{"t": plat("tizen")}, "t", false, "", "", errcode.UnsupportedCapability, "platform tizen is not supported yet"},
		{"webos", map[string]config.Target{"t": plat("webos")}, "t", false, "", "", errcode.UnsupportedCapability, "platform webos is not supported yet"},
		{"empty name, one ios", map[string]config.Target{"phone": plat("ios")}, "", false, "apple", "phone", "", ""},
		{"unknown name", map[string]config.Target{"t": plat("ios")}, "x", false, "", "", errcode.InvalidInput, `unknown target "x"`},
		{"unknown platform", map[string]config.Target{"t": plat("x")}, "t", false, "", "", errcode.InvalidInput, `unsupported target platform "x"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			android, apple := &markOpener{name: "android"}, &markOpener{name: "apple"}
			b := ByPlatform{Android: android, Apple: apple}
			if c.noApple {
				b.Apple = nil
			}
			o, err := b.Open(context.Background(), Options{Config: cfg(c.targets, demoApp), TargetName: c.target})
			if c.code != "" {
				code, msg := codeOf(t, err)
				if code != c.code || msg != c.msg {
					t.Fatalf("got %s %q", code, msg)
				}
				if len(android.calls)+len(apple.calls) != 0 {
					t.Fatal("an opener was called")
				}
				return
			}
			if err != nil || o.Serial != c.want {
				t.Fatalf("got %+v %v", o, err)
			}
			fake := android
			if c.want == "apple" {
				fake = apple
			}
			if len(fake.calls) != 1 || fake.calls[0].TargetName != c.got {
				t.Fatalf("calls: %+v", fake.calls)
			}
		})
	}
}

func TestByPlatformWithoutAndroidOpener(t *testing.T) {
	_, err := ByPlatform{}.Open(context.Background(), Options{Config: cfg(map[string]config.Target{"t": plat("android")}, demoApp), TargetName: "t"})
	if code, msg := codeOf(t, err); code != errcode.UnavailableFeature || msg != "no android opener is configured" {
		t.Fatalf("got %s %q", code, msg)
	}
}
