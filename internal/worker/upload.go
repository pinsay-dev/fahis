package worker

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// handleUpload stores a verified APK: PUT /v1/artifacts/{sha256} (P4-11). The body is streamed to a temporary file
// while it is hashed; nothing is kept unless the hash, size, format and package all check out.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	want := r.PathValue("sha256")
	if !lowerHex64.MatchString(want) {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "the path must be a lowercase 64-character SHA-256")
		return
	}
	n := r.ContentLength
	if n < 0 {
		s.fail(w, http.StatusLengthRequired, errcode.InvalidInput, "Content-Length is required")
		return
	}
	if n > s.cfg.Policy.MaxArtifactBytes {
		s.fail(w, http.StatusRequestEntityTooLarge, errcode.InvalidInput, "the upload exceeds the worker's maxArtifactBytes")
		return
	}
	tmp, err := os.CreateTemp(s.uploadsDir, "up-*")
	if err != nil {
		s.fail(w, http.StatusInternalServerError, errcode.DriverError, "the upload could not be stored")
		return
	}
	tmpPath := tmp.Name()
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(tmpPath)
		}
	}()
	h := sha256.New()
	// Content-Length is required above, so the deadline follows from it (chunked uploads are refused with 411).
	budget := uploadReadBudget(n)
	endRead := setBodyDeadline(w, budget)
	written, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r.Body, n+1))
	endRead(err)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if isReadTimeout(err) {
		s.failBodyTimeout(w, budget)
		return
	}
	if err != nil {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "the upload could not be read")
		return
	}
	if written != n {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "the upload size does not match Content-Length")
		return
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "the upload does not match its SHA-256")
		return
	}
	info, err := android.ReadAPKInfo(tmpPath)
	if err != nil {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "the upload is not an APK")
		return
	}
	if !s.cfg.Policy.AllowsApp(info.Package) {
		s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "the APK's package is not allowed by the worker policy")
		return
	}
	final := filepath.Join(s.uploadsDir, want+".apk")
	if _, err := os.Stat(final); err != nil {
		if err := os.Rename(tmpPath, final); err != nil {
			// A concurrent identical upload may have stored it first (Windows refuses to replace): that is success.
			if _, serr := os.Stat(final); serr != nil {
				s.fail(w, http.StatusInternalServerError, errcode.DriverError, "the upload could not be stored")
				return
			}
		} else {
			keep = true
		}
	}
	s.log.Printf("stored upload %s (%d bytes)", want[:12], written)
	s.write(w, http.StatusOK, okEnv(Upload{SHA256: want, Size: written, AppID: info.Package, Platform: "android"}))
}
