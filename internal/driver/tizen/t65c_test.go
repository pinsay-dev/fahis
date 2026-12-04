package tizen

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const cfgHead = `<widget xmlns="http://www.w3.org/ns/widgets" xmlns:tizen="http://tizen.org/ns/widgets" id="x">`

func TestConfigIdentityStrictness(t *testing.T) {
	cases := map[string]struct {
		cfg  string
		code errcode.Code
	}{
		"duplicate application": {cfgHead + `<tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/><tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/></widget>`, errcode.InvalidInput},
		"duplicate widget":      {cfgHead + `<widget id="y"/><tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/></widget>`, errcode.InvalidInput},
		"duplicate id attr":     {cfgHead + `<tizen:application id="Allowed000.app" id="EvilApp999.evil" package="Allowed000"/></widget>`, errcode.InvalidInput},
		"nested application":    {cfgHead + `<feature name="f"><tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/></feature></widget>`, errcode.InvalidInput},
		"root not widget":       {`<root xmlns:tizen="http://tizen.org/ns/widgets"><tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/></root>`, errcode.InvalidInput},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "a.wgt")
			writeWGT(t, p, []byte(tc.cfg), nil)
			r := &fakeRunner{}
			err := testCLI(r).Install(context.Background(), testSerial, driver.AppArtifact{Path: p, ID: testApp})
			wantCode(t, err, tc.code)
			if len(r.got()) != 0 {
				t.Fatalf("commands ran: %v", r.got())
			}
		})
	}
}

func TestInstallPackageMismatch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wgt")
	writeWGT(t, p, []byte(cfgHead+`<tizen:application id="FahisDemo0.demoweb" package="OtherPkg99"/></widget>`), nil)
	r := &fakeRunner{}
	err := testCLI(r).Install(context.Background(), testSerial, driver.AppArtifact{Path: p, ID: testApp})
	wantCode(t, err, errcode.PolicyDenied)
	if len(r.got()) != 0 {
		t.Fatalf("commands ran: %v", r.got())
	}
}

func TestSerialsWithLeadingDashRejected(t *testing.T) {
	for _, s := range []string{"-o", "--open", "---"} {
		r := &fakeRunner{}
		c := testCLI(r)
		ctx := context.Background()
		wantCode(t, c.Launch(ctx, s, testApp), errcode.InvalidInput)
		wantCode(t, c.Terminate(ctx, s, testApp), errcode.InvalidInput)
		wantCode(t, c.Forward(ctx, s, 1000, 2000), errcode.InvalidInput)
		wantCode(t, c.Install(ctx, s, driver.AppArtifact{Path: "x.wgt", ID: testApp}), errcode.InvalidInput)
		if len(r.got()) != 0 {
			t.Fatalf("%q: commands ran: %v", s, r.got())
		}
	}
}

func TestDevicesSkipsSeparatorLines(t *testing.T) {
	out := "List of devices attached\n-----------------\n" + testSerial + "\tdevice\tUN55TV\n---\t---\t---\nemulator-26101\tdevice\tt-1\n"
	r := &fakeRunner{reply: replyWith(out)}
	devs, err := testCLI(r).Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 || string(devs[0].ID) != testSerial || string(devs[1].ID) != "emulator-26101" {
		t.Fatalf("got %+v", devs)
	}
}

func TestInstallRejectsOptionLikeFileName(t *testing.T) {
	p := filepath.Join(t.TempDir(), "-flag.wgt")
	writeWGT(t, p, demoConfig(t), nil)
	r := &fakeRunner{}
	err := testCLI(r).Install(context.Background(), testSerial, driver.AppArtifact{Path: p, ID: testApp})
	wantCode(t, err, errcode.InvalidInput)
	if len(r.got()) != 0 {
		t.Fatalf("commands ran: %v", r.got())
	}
}
