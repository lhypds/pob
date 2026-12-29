package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// filesServer is a server over a root laid out as ~/.pob is: settings.json and
// app.log at the top, one instance below, and a second instance beside it that
// nothing may reach.
func filesServer(t *testing.T) (base, root string) {
	t.Helper()
	root = t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("settings.json", `{"server": true}`)
	write("app.log", "Pob started\n")
	write("pb-aaaa/instance.log", "line\n")
	write("pb-aaaa/src/main.macro.psl", "click()\n")
	write("pb-aaaa/logs/20260101/session.json", "{}")
	write("pb-aaaa/.lock", "")
	write("pb-bbbb/src/main.macro.psl", "theirs\n")
	write("secret.txt", "not served\n")

	port := freePort(t)
	server := New("pb-aaaa", &fakeTarget{}, nil)
	server.SetFiles(root, filepath.Join(root, "pb-aaaa"))
	if err := server.Start(port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Stop)
	return fmt.Sprintf("http://127.0.0.1:%d", port), root
}

func request(t *testing.T, method, url, body string, header map[string]string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range header {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(data)
}

// A folder lists folders first, and says which of its files may be written.
func TestFilesListsTheInstance(t *testing.T) {
	base, _ := filesServer(t)
	status, _, body := request(t, "GET", base+"/api/files?path=instance", "", nil)
	if status != http.StatusOK {
		t.Fatalf("GET files = %d %s", status, body)
	}
	var listing struct {
		Path    string
		Entries []fileEntry
	}
	if err := json.Unmarshal([]byte(body), &listing); err != nil {
		t.Fatal(err)
	}
	var names []string
	writable := map[string]bool{}
	for _, entry := range listing.Entries {
		names = append(names, entry.Name)
		writable[entry.Name] = entry.Writable
	}
	if want := "[logs src .lock instance.log]"; fmt.Sprint(names) != want {
		t.Errorf("entries %v, want %s", names, want)
	}
	if writable["instance.log"] || writable[".lock"] || writable["logs"] {
		t.Errorf("a record or the lock is listed as writable: %v", writable)
	}
}

// What can be read, and what a read says about itself.
func TestFileReads(t *testing.T) {
	base, _ := filesServer(t)
	for path, want := range map[string]string{
		"settings.json":               `{"server": true}`,
		"app.log":                     "Pob started\n",
		"instance/instance.log":       "line\n",
		"instance/src/main.macro.psl": "click()\n",
	} {
		status, header, body := request(t, "GET", base+"/api/file?path="+path, "", nil)
		if status != http.StatusOK || body != want {
			t.Errorf("GET %s = %d %q, want %q", path, status, body, want)
		}
		if header.Get(headerModified) == "" {
			t.Errorf("GET %s carries no %s", path, headerModified)
		}
	}
	_, header, _ := request(t, "GET", base+"/api/file?path=instance/src/main.macro.psl", "", nil)
	if header.Get(headerWritable) != "true" {
		t.Errorf("the macro is not writable: %v", header)
	}
	_, header, _ = request(t, "GET", base+"/api/file?path=app.log", "", nil)
	if header.Get(headerWritable) != "false" {
		t.Errorf("app.log is writable: %v", header)
	}
}

// Nothing but settings.json, app.log and this instance can be named.
func TestFileRefusesEverythingElse(t *testing.T) {
	base, root := filesServer(t)
	// A link out of the instance, to the instance beside it.
	if err := os.Symlink(filepath.Join(root, "pb-bbbb"), filepath.Join(root, "pb-aaaa", "other")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	for _, path := range []string{
		"secret.txt",
		"pb-bbbb/src/main.macro.psl",
		"instance/../secret.txt",
		"instance/../pb-bbbb/src/main.macro.psl",
		"../" + filepath.Base(root) + "/secret.txt",
		"/etc/passwd",
		"instance/other/src/main.macro.psl",
		"",
	} {
		status, _, body := request(t, "GET", base+"/api/file?path="+path, "", nil)
		if status == http.StatusOK {
			t.Errorf("GET %q was served: %q", path, body)
		}
		status, _, _ = request(t, "PUT", base+"/api/file?path="+path, "x", nil)
		if status == http.StatusOK {
			t.Errorf("PUT %q was accepted", path)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(root, "pb-bbbb", "src", "main.macro.psl")); string(data) != "theirs\n" {
		t.Errorf("the other instance's macro was written: %q", data)
	}
	// The link is left out of the listing it sits in.
	_, _, body := request(t, "GET", base+"/api/files?path=instance", "", nil)
	if strings.Contains(body, `"other"`) {
		t.Errorf("a link out of the instance is listed: %s", body)
	}
}

// A write replaces the file, a record refuses one, and a file that changed
// since it was read is not overwritten unless the page says so.
func TestFileWrites(t *testing.T) {
	base, root := filesServer(t)
	macro := filepath.Join(root, "pb-aaaa", "src", "main.macro.psl")
	url := base + "/api/file?path=instance/src/main.macro.psl"

	_, header, _ := request(t, "GET", url, "", nil)
	seen := header.Get(headerModified)
	status, _, body := request(t, "PUT", url, "move(1, 2)\n", map[string]string{headerModified: seen})
	if status != http.StatusOK {
		t.Fatalf("PUT = %d %s", status, body)
	}
	if data, _ := os.ReadFile(macro); string(data) != "move(1, 2)\n" {
		t.Errorf("the macro is %q", data)
	}

	// The time the first read saw is stale now.
	status, _, _ = request(t, "PUT", url, "stale\n", map[string]string{headerModified: seen})
	if status != http.StatusConflict {
		t.Errorf("a stale PUT = %d, want 409", status)
	}
	if data, _ := os.ReadFile(macro); string(data) != "move(1, 2)\n" {
		t.Errorf("a refused write changed the macro: %q", data)
	}
	// Without the header it overwrites.
	if status, _, _ = request(t, "PUT", url, "forced\n", nil); status != http.StatusOK {
		t.Errorf("an unconditional PUT = %d", status)
	}

	// A file that is not there yet is made.
	status, _, _ = request(t, "PUT", base+"/api/file?path=instance/src/helper.macro", "click()\n", nil)
	if data, _ := os.ReadFile(filepath.Join(root, "pb-aaaa", "src", "helper.macro")); status != http.StatusOK || string(data) != "click()\n" {
		t.Errorf("a new file: %d %q", status, data)
	}

	for _, path := range []string{"app.log", "instance/instance.log", "instance/.lock", "instance/logs/20260101/session.json"} {
		if status, _, _ := request(t, "PUT", base+"/api/file?path="+path, "x", nil); status != http.StatusForbidden {
			t.Errorf("PUT %s = %d, want 403", path, status)
		}
	}
	if status, _, _ := request(t, "PUT", base+"/api/file?path=settings.json", `{"server": false}`, nil); status != http.StatusOK {
		t.Errorf("PUT settings.json = %d", status)
	}
	// Nothing is left behind beside the files.
	left, _ := filepath.Glob(filepath.Join(root, "pb-aaaa", "src", ".pob-write-*"))
	if len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A long log comes as its end, and what is only an end cannot be written back.
func TestFileReadsTheEndOfALongFile(t *testing.T) {
	base, root := filesServer(t)
	long := strings.Repeat("a", maxTextRead) + "the end\n"
	if err := os.WriteFile(filepath.Join(root, "pb-aaaa", "src", "long.macro"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	status, header, body := request(t, "GET", base+"/api/file?path=instance/src/long.macro", "", nil)
	if status != http.StatusOK || len(body) != maxTextRead || !strings.HasSuffix(body, "the end\n") {
		t.Errorf("GET = %d, %d bytes", status, len(body))
	}
	if header.Get(headerTruncated) != "true" || header.Get(headerWritable) != "false" {
		t.Errorf("a truncated read says %v", header)
	}
}
