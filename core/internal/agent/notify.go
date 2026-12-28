package agent

// notify: a macro saying something to somebody who is not at the machine.
//
//	notify("gift", "the upload finished")
//
// The first argument names a server in settings.json's `notify` — a gift hooks
// server's POST /notify — and the second is what to tell it. gift puts it on
// its dashboard and pushes it on to the phones registered with it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"pob/core/internal/applog"
)

// macroNotifyKeyword sends a notification to a server named in settings.json.
const macroNotifyKeyword = "notify"

// notifyLimit is how long a notify waits on the server. A notification is a
// line said in passing, and a server that is not answering is not something a
// macro waits a minute on.
const notifyLimit = 10 * time.Second

// What gift takes: a title of a line, and a longer message under it.
const (
	notifyMaxTitle   = 200
	notifyMaxMessage = 4000
	notifyApp        = "pob"
)

// notifyEndpoint is the URL a target's setting comes to. An address written
// without a path is the server itself, and the notifications go to /notify on
// it; one written without a scheme is http, which is what a server on the
// local network speaks.
func notifyEndpoint(setting string) (string, error) {
	setting = strings.TrimSpace(setting)
	if !strings.Contains(setting, "://") {
		setting = "http://" + setting
	}
	u, err := url.Parse(setting)
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%s is not http or https", u.Scheme)
	}
	if u.Host == "" {
		return "", fmt.Errorf("it names no host")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/notify"
	}
	return u.String(), nil
}

// notifyBody is the notification as gift reads it. The title is the message's
// first line, cut to what gift takes; a message that is more than its title
// goes along whole underneath.
func notifyBody(message string) map[string]string {
	message = strings.TrimSpace(message)
	title, _, _ := strings.Cut(message, "\n")
	title = truncate(strings.TrimSpace(title), notifyMaxTitle)
	body := map[string]string{"title": title, "app": notifyApp}
	if title != message {
		body["message"] = truncate(message, notifyMaxMessage)
	}
	return body
}

// runMacroNotify sends one notification and waits for the server to take it.
// A target nobody set, a server that is not there and one that refused it are
// all a step that failed, and the replay carries on past it either way.
func (r *Runner) runMacroNotify(ctx context.Context, run *macroRun, target, message string) bool {
	sessionID := run.sessionID
	target = strings.TrimSpace(target)
	if strings.TrimSpace(message) == "" {
		applog.Logf("[%s] Macro notify was written with an empty message — skipping", sessionID)
		return false
	}

	targets := r.cfg.NotifyTargets()
	setting, known := targets[target]
	if !known {
		names := make([]string, 0, len(targets))
		for name := range targets {
			names = append(names, name)
		}
		sort.Strings(names)
		have := "it has none"
		if len(names) > 0 {
			have = "it has " + strings.Join(names, ", ")
		}
		applog.Logf("[%s] Macro notify(%q, …) — settings.json's \"notify\" has no server called %q (%s) — skipping",
			sessionID, target, target, have)
		return false
	}
	endpoint, err := notifyEndpoint(setting)
	if err != nil {
		applog.Logf("[%s] Macro notify(%q, …) — %q in settings.json is not a URL to post to: %v — skipping", sessionID, target, setting, err)
		return false
	}

	applog.Logf("[%s] Macro notify(%q, %q)", sessionID, target, truncate(oneLine(message), 80))
	payload, _ := json.Marshal(notifyBody(message))

	waited, cancel := context.WithTimeout(ctx, notifyLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(waited, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		applog.Logf("[%s] Macro notify(%q, …) failed: %v", sessionID, target, err)
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			applog.Logf("[%s] Macro notify(%q, …) was stopped with the run", sessionID, target)
		} else {
			applog.Logf("[%s] Macro notify(%q, …) failed: %v", sessionID, target, err)
		}
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		said, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		applog.Logf("[%s] Macro notify(%q, …) — %s answered %s%s", sessionID, target, endpoint, resp.Status, shellSaid(said))
		return false
	}
	return true
}
