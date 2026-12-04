package apple

import (
	"errors"
	"os"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestClaimPortExcludesASecondOpen(t *testing.T) {
	p := 30000 + os.Getpid()%900
	f1, err := claimPort(p)
	if err != nil || f1 == nil {
		t.Fatalf("first claim = %v, %v", f1, err)
	}
	f2, err := claimPort(p)
	if err != nil || f2 != nil {
		t.Fatalf("second claim = %v, %v, want nil, nil", f2, err)
	}
	if !portClaimedElsewhere(p) {
		t.Fatal("portClaimedElsewhere = false while claimed")
	}
	f1.Close()
	f3, err := claimPort(p)
	if err != nil || f3 == nil {
		t.Fatalf("claim after close = %v, %v", f3, err)
	}
	f3.Close()

	c1, err := reservePort(p)
	if err != nil {
		t.Fatalf("reservePort: %v", err)
	}
	_, err = reservePort(p)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}
	releasePort(p, c1)
	c2, err := reservePort(p)
	if err != nil {
		t.Fatalf("reservePort after release: %v", err)
	}
	releasePort(p, c2)
}
