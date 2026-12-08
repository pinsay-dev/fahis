package target

import (
	"context"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type markOpener struct {
	name  string
	calls []Options
}

func (m *markOpener) Open(_ context.Context, o Options) (*Opened, error) {
	m.calls = append(m.calls, o)
	return &Opened{Serial: m.name}, nil
}

func routedConfig() config.Config {
	remote := androidTarget()
	remote.Worker = "lab"
	return cfg(map[string]config.Target{"local": androidTarget(), "remote": remote}, demoApp)
}

func TestRoutedSendsWorkerTargetsToRemote(t *testing.T) {
	local, remote := &markOpener{name: "local"}, &markOpener{name: "remote"}
	r := Routed{Local: local, Remote: remote}
	for name, want := range map[string]string{"local": "local", "remote": "remote"} {
		o := Options{Config: routedConfig(), TargetName: name}
		got, err := r.Open(context.Background(), o)
		if err != nil || got.Serial != want {
			t.Fatalf("%s: %+v %v", name, got, err)
		}
	}
	if len(local.calls) != 1 || len(remote.calls) != 1 {
		t.Fatalf("calls: local %d remote %d", len(local.calls), len(remote.calls))
	}
}

func TestRoutedErrors(t *testing.T) {
	_, err := Routed{Local: &markOpener{}}.Open(context.Background(), Options{Config: routedConfig(), TargetName: "remote"})
	wantCode(t, err, errcode.UnavailableFeature)
	_, err = Routed{Local: &markOpener{}, Remote: &markOpener{}}.Open(context.Background(), Options{Config: routedConfig(), TargetName: "nope"})
	wantCode(t, err, errcode.InvalidInput)
}

func TestRoutedRefusalText(t *testing.T) {
	_, err := Routed{Local: &markOpener{}, RemoteRefusal: "use the worker host"}.Open(context.Background(), Options{Config: routedConfig(), TargetName: "remote"})
	wantCode(t, err, errcode.UnavailableFeature)
	if e, _ := errcode.As(err); e == nil || e.Message != "use the worker host" {
		t.Fatalf("message: %v", err)
	}
}

func TestRoutedEmptyNameRoutesTheOnlyTarget(t *testing.T) {
	local, remote := &markOpener{name: "local"}, &markOpener{name: "remote"}
	r := Routed{Local: local, Remote: remote}
	only := androidTarget()
	only.Worker = "lab"
	got, err := r.Open(context.Background(), Options{Config: cfg(map[string]config.Target{"only": only}, demoApp)})
	if err != nil || got.Serial != "remote" {
		t.Fatalf("single worker target: %+v %v", got, err)
	}
	if n := len(remote.calls); n != 1 || remote.calls[0].TargetName != "only" {
		t.Fatalf("the remote opener must get the resolved target name: %+v", remote.calls)
	}
	got, err = r.Open(context.Background(), Options{Config: routedConfig()})
	if err != nil || got.Serial != "local" {
		t.Fatalf("several targets: %+v %v", got, err)
	}
}

func TestRoutedSendsTestingBotTargetsToCloud(t *testing.T) {
	tbt := androidTarget()
	tbt.TestingBot = &config.TestingBot{AppURL: "tb://x"}
	c := cfg(map[string]config.Target{"cloud": tbt, "local": androidTarget()}, demoApp)
	local, cloud := &markOpener{name: "local"}, &markOpener{name: "cloud"}
	got, err := Routed{Local: local, Cloud: cloud}.Open(context.Background(), Options{Config: c, TargetName: "cloud"})
	if err != nil || got.Serial != "cloud" || len(local.calls) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	_, err = Routed{Local: local}.Open(context.Background(), Options{Config: c, TargetName: "cloud"})
	wantCode(t, err, errcode.UnavailableFeature)
}
