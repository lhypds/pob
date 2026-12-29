package server

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The instance's files, for the menu page.
//
// The toolbar has six buttons that open something — settings.json, the
// instance folder, the logs folder, the two logs, the macro — and on the
// window they open it in an editor on the machine. From a page that is the
// wrong place: whoever pressed the button is holding a phone, or sitting at
// another desk, and the editor comes up on a screen they are not looking at.
// So the page reads and writes the files itself, through these three:
//
//	GET /api/files?path=instance/logs      what is in a folder
//	GET /api/file?path=instance/instance.log   a file's bytes
//	PUT /api/file?path=settings.json       replace a file with the body
//
// A path is one of three things and nothing else: settings.json and app.log,
// which sit at the root every instance shares, and instance, which is this
// instance's own directory, with anything below it. The instance's id is not
// in the path — one instance runs behind one port, so "instance" is this one —
// and nothing outside those three can be named: no other instance, nothing
// above the root, and not through a link that points out of them either.
//
// What can be written is narrower than what can be read. The logs are a
// record, and a record that can be edited from the network is not one; the
// lock file is how a second launch is turned away; pictures are not text.
// Everything else under the instance, and settings.json, takes a PUT.
//
// Writing carries the same weight as the rest of this port, and that is worth
// saying plainly: the macro is a program — it can run a shell line — so being
// able to write it and press Execute is being able to run a command on the
// machine. /api/control already hands over the keyboard and the mouse to
// anyone who can reach the port, so this opens nothing that was shut; it is
// one more reason "server": false exists.

const (
	// A file read as text is cut to its last maxTextRead bytes: a log grows
	// without limit, and the end of it is the part being asked about.
	maxTextRead = 2 << 20
	// Pictures are served whole, up to this.
	maxImageRead = 32 << 20

	// How a read says what it is a read of, for a page that wants to write it
	// back: when the file last changed, whether it may be written, and whether
	// what came was only the end of it.
	headerModified  = "X-Pob-Modified"
	headerWritable  = "X-Pob-Writable"
	headerTruncated = "X-Pob-Truncated"
)

// files is where the two directories are.
type files struct {
	root     string // ~/.pob: settings.json and app.log
	instance string // ~/.pob/<instance>
}

// SetFiles tells the server where the instance keeps its files. Without it the
// three addresses above answer that there are none.
func (s *Server) SetFiles(root, instanceDir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files = &files{root: root, instance: instanceDir}
}

func (s *Server) currentFiles() *files {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.files
}

var (
	errNoSuchPath = errors.New("no such path: settings.json, app.log, or instance/…")
	errOutside    = errors.New("that path leads outside the instance")
)

// resolve turns a path as the page writes it into a file on disk, and says
// whether it may be written.
func (f *files) resolve(name string) (abs string, writable bool, err error) {
	if strings.ContainsAny(name, "\\\x00") {
		return "", false, errNoSuchPath
	}
	clean := path.Clean("/" + name)[1:]
	switch {
	case clean == "settings.json":
		return filepath.Join(f.root, "settings.json"), true, nil
	case clean == "app.log":
		return filepath.Join(f.root, "app.log"), false, nil
	case clean == "instance":
		return f.instance, false, nil
	case strings.HasPrefix(clean, "instance/"):
	default:
		return "", false, errNoSuchPath
	}
	rel := strings.TrimPrefix(clean, "instance/")
	abs = filepath.Join(f.instance, filepath.FromSlash(rel))
	if !within(f.instance, abs) {
		return "", false, errOutside
	}
	return abs, writableInInstance(rel), nil
}

// writableInInstance is the rule for what a PUT may replace under the
// instance directory: not the records, not the lock, not pictures.
func writableInInstance(rel string) bool {
	base := path.Base(rel)
	if base == ".lock" || rel == "logs" || strings.HasPrefix(rel, "logs/") {
		return false
	}
	switch strings.ToLower(path.Ext(base)) {
	case ".log", ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return false
	}
	return true
}

// within reports whether target, once every link on the way to it has been
// followed, is still inside base. A file that is not there yet is judged by
// the deepest part of its path that is.
func within(base, target string) bool {
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return false
	}
	probe := target
	for {
		real, err := filepath.EvalSymlinks(probe)
		if err == nil {
			rel, err := filepath.Rel(realBase, real)
			return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return false
		}
		probe = parent
	}
}

func imageType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// fileEntry is one row of a folder.
type fileEntry struct {
	Name     string `json:"name"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // Unix seconds
	Writable bool   `json:"writable"`
	Image    bool   `json:"image,omitempty"`
}

func filesError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNoSuchPath), errors.Is(err, fs.ErrNotExist):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errOutside), errors.Is(err, fs.ErrPermission):
		writeJSONError(w, http.StatusForbidden, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

// serveFiles answers /api/files: what is in a folder, folders first.
func (s *Server) serveFiles(w http.ResponseWriter, r *http.Request) {
	f := s.currentFiles()
	if f == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no files are attached to this server")
		return
	}
	if !isRead(r) {
		w.Header().Set("Allow", "GET")
		writeJSONError(w, http.StatusMethodNotAllowed, "GET to list a folder")
		return
	}
	name := r.URL.Query().Get("path")
	if name == "" {
		name = "instance"
	}
	dir, _, err := f.resolve(name)
	if err != nil {
		filesError(w, err)
		return
	}
	listing, err := os.ReadDir(dir)
	if err != nil {
		filesError(w, err)
		return
	}
	clean := path.Clean("/" + name)[1:]
	entries := make([]fileEntry, 0, len(listing))
	for _, item := range listing {
		info, err := item.Info()
		if err != nil {
			continue
		}
		// What a link points at is what would be opened, so that is what the
		// row describes — and a link out of the instance is left off, since
		// opening it would be refused.
		if info.Mode()&fs.ModeSymlink != 0 {
			target := filepath.Join(dir, item.Name())
			if !within(f.instance, target) {
				continue
			}
			if info, err = os.Stat(target); err != nil {
				continue
			}
		}
		_, writable, _ := f.resolve(clean + "/" + item.Name())
		entries = append(entries, fileEntry{
			Name:     item.Name(),
			Dir:      info.IsDir(),
			Size:     info.Size(),
			Modified: info.ModTime().Unix(),
			Writable: writable && !info.IsDir(),
			Image:    imageType(item.Name()) != "",
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return entries[i].Name < entries[j].Name
	})
	s.touch()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"path": clean, "entries": entries})
}

// serveFile answers /api/file: a GET reads, a PUT replaces.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	f := s.currentFiles()
	if f == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "no files are attached to this server")
		return
	}
	abs, writable, err := f.resolve(r.URL.Query().Get("path"))
	if err != nil {
		filesError(w, err)
		return
	}
	switch {
	case isRead(r):
		s.touch()
		readFile(w, abs, writable)
	case r.Method == http.MethodPut:
		if !writable {
			writeJSONError(w, http.StatusForbidden, "that file is read-only here")
			return
		}
		s.touch()
		s.writeFile(w, r, abs)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeJSONError(w, http.StatusMethodNotAllowed, "GET to read, PUT to write")
	}
}

func readFile(w http.ResponseWriter, abs string, writable bool) {
	file, err := os.Open(abs)
	if err != nil {
		filesError(w, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		filesError(w, err)
		return
	}
	if info.IsDir() {
		writeJSONError(w, http.StatusBadRequest, "that is a folder — list it with /api/files")
		return
	}

	header := w.Header()
	header.Set("Cache-Control", "no-store")
	// Nothing here is to be run as a page, whatever its bytes look like.
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set(headerModified, strconv.FormatInt(info.ModTime().UnixNano(), 10))

	if contentType := imageType(abs); contentType != "" {
		if info.Size() > maxImageRead {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "that picture is too large to send")
			return
		}
		header.Set("Content-Type", contentType)
		header.Set(headerWritable, "false")
		_, _ = io.Copy(w, file)
		return
	}

	truncated := info.Size() > maxTextRead
	if truncated {
		if _, err := file.Seek(-maxTextRead, io.SeekEnd); err != nil {
			filesError(w, err)
			return
		}
	}
	header.Set("Content-Type", "text/plain; charset=utf-8")
	// The end of a file is not the file: writing it back would cut the rest
	// off, so a truncated read is never a writable one.
	header.Set(headerWritable, strconv.FormatBool(writable && !truncated))
	header.Set(headerTruncated, strconv.FormatBool(truncated))
	_, _ = io.Copy(w, io.LimitReader(file, maxTextRead))
}

// writeFile replaces a file with the request's body.
//
// X-Pob-Modified, when the request carries it, is the time the page read the
// file at: if the file has changed since — the recorder appended to the macro,
// the shell rewrote instance.json — the write is refused with 409 rather than
// quietly undoing that. A request without the header overwrites.
func (s *Server) writeFile(w http.ResponseWriter, r *http.Request, abs string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "could not read the body")
		return
	}
	if len(body) > maxBody {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "too large: a megabyte is the most a write takes")
		return
	}

	mode := fs.FileMode(0o644)
	info, err := os.Stat(abs)
	switch {
	case err == nil && info.IsDir():
		writeJSONError(w, http.StatusBadRequest, "that is a folder")
		return
	case err == nil:
		mode = info.Mode().Perm()
		if seen := r.Header.Get(headerModified); seen != "" &&
			seen != strconv.FormatInt(info.ModTime().UnixNano(), 10) {
			writeJSONError(w, http.StatusConflict, "the file has changed on the machine since it was read")
			return
		}
	case !errors.Is(err, fs.ErrNotExist):
		filesError(w, err)
		return
	}

	// Written beside the file and moved over it, so a reader — the core
	// loading the macro, the shell reading settings — sees the old file or
	// the new one and never half of either.
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		filesError(w, err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".pob-write-*")
	if err != nil {
		filesError(w, err)
		return
	}
	tmpName := tmp.Name()
	_, err = tmp.Write(body)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmpName, mode)
	}
	if err == nil {
		err = os.Rename(tmpName, abs)
	}
	if err != nil {
		_ = os.Remove(tmpName)
		filesError(w, err)
		return
	}

	info, err = os.Stat(abs)
	if err != nil {
		filesError(w, err)
		return
	}
	if s.logf != nil {
		s.logf("Server: wrote %s (%d bytes)", abs, len(body))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"size":     info.Size(),
		"modified": strconv.FormatInt(info.ModTime().UnixNano(), 10),
	})
}
