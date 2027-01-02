// The watch page: a window of this app with its settings. The camera program on this computer has the page and shows it
// to people on another network; see docs/watch-page.md.

package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	watchTitle = "Galaxia Watch Page"
	watchPath  = "/visitors"
)

// findWatchPage says what to do where the camera program at an address does not have the watch page.
func findWatchPage(ctx context.Context, client *http.Client, address string) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address+watchPath, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("the camera program does not run on this computer. It has the watch page: " +
			"run galaxia-cameras-setup.exe here")
	}
	defer response.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode != http.StatusOK || !strings.Contains(string(page), "/visitors.json") {
		return errors.New("the camera program on this computer is too old for the watch page: " +
			"run the newest galaxia-cameras-setup.exe here")
	}
	return nil
}

func (a *app) watchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/watch/open", func(w http.ResponseWriter, r *http.Request) {
		if err := findWatchPage(r.Context(), a.client, cameraProgram); err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		place, err := a.recordingsPlace()
		if err == nil {
			err = a.watch.open(watchTitle, cameraProgram+watchPath, place, true)
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "the watch page's window did not open: "+err.Error())
			return
		}
		writeJson(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
