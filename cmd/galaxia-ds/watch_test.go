package main

import (
	"context"
	"github.com/DavidMasin/galaxia-fms/camera"
	"github.com/stretchr/testify/assert"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestFindWatchPage(t *testing.T) {
	find := func(handler http.Handler) error {
		server := httptest.NewServer(handler)
		defer server.Close()
		return findWatchPage(context.Background(), http.DefaultClient, server.URL)
	}
	assert.ErrorContains(t, find(http.NotFoundHandler()), "too old")
	assert.ErrorContains(t, find(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<h1>Hello</h1>"))
	})), "too old")
	receiver, err := camera.NewReceiver(t.TempDir())
	assert.Nil(t, err)
	assert.ErrorContains(t, find(receiver), "too old")
	receiver.Visitors, err = camera.NewVisitors(receiver, filepath.Join(t.TempDir(), "visitors.json"), "127.0.0.1", 0, "")
	assert.Nil(t, err)
	assert.Nil(t, find(receiver))

	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	assert.ErrorContains(t, findWatchPage(context.Background(), http.DefaultClient, server.URL), "does not run")
}
