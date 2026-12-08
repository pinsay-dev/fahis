package tbtest

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
)

// multipartFile returns the bytes of the "file" part of a multipart body.
func multipartFile(r *http.Request, body []byte) ([]byte, bool) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || params["boundary"] == "" {
		return nil, false
	}
	mr := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		p, err := mr.NextPart()
		if err != nil {
			return nil, false
		}
		if p.FormName() == "file" {
			b, err := io.ReadAll(p)
			return b, err == nil
		}
	}
}
