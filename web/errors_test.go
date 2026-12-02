package web

import (
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"testing"
)

func TestStoreErrorsAre500(t *testing.T) {
	e := newEnv(t)
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	e.st.Close()
	for _, path := range []string{"/", jobPath(idPlatform), "/tracks", "/pipeline", "/close", "/health"} {
		code, body := e.get(path)
		if code != http.StatusInternalServerError {
			t.Errorf("GET %s = %d, want 500", path, code)
		}
		mustContain(t, body, "Erro interno")
	}
	for _, path := range []string{jobPath(idPlatform) + "/state", jobPath(idPlatform) + "/notes", jobPath(idPlatform) + "/interview"} {
		if rec := e.post(path, url.Values{"to": {"saved"}, "track": {"system_design"}}); rec.Code != http.StatusInternalServerError {
			t.Errorf("POST %s = %d, want 500", path, rec.Code)
		}
	}
	rec := e.post("/evidence", url.Values{"track": {"system_design"}, "item": {"chat"}, "self_score": {"4"}})
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("POST /evidence = %d, want 500", rec.Code)
	}
}
