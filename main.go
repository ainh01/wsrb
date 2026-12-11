package main

import (
	"embed"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"strings"
)

//go:embed web
var webFS embed.FS

const port = 3032 // no .env, port is fixed in code

func main() {
	store := NewStore()
	store.StartPoolRefresher()

	mux := http.NewServeMux()

	// --- API ---
	mux.HandleFunc("/api/v1/config", store.handleConfig)
	mux.HandleFunc("/api/v1/reset", store.handleReset)
	mux.HandleFunc("/api/catalog", store.handleCatalog)
	mux.HandleFunc("/api/v1/servers/pool", store.handleServerPool)
	mux.HandleFunc("/api/v1/servers/refresh", store.handleServerPoolRefresh)
	mux.HandleFunc("/api/v1/receivers", store.handleReceivers)
	mux.HandleFunc("/api/v1/receivers/heartbeat", store.handleReceiverHeartbeat)
	mux.HandleFunc("/api/v1/receivers/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/next-batch") {
			store.handleNextBatch(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "/batches/") && strings.HasSuffix(r.URL.Path, "/start") {
			store.handleBatchStart(w, r)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/api/v1/whoami", store.handleWhoAmI)
	mux.HandleFunc("/api/v1/senders/register", store.handleSenderRegister)
	mux.HandleFunc("/api/v1/senders", store.handleSendersList)
	mux.HandleFunc("/api/v1/senders/", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/poll"):
			store.handleSenderPoll(w, r)
		case strings.HasSuffix(r.URL.Path, "/report"):
			store.handleSenderReport(w, r)
		case strings.HasSuffix(r.URL.Path, "/disconnect"):
			store.handleSenderDisconnect(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/api/v1/batches", store.handleBatches)
	mux.HandleFunc("/api/v1/tracks", store.handleTracks)
	mux.HandleFunc("/api/v1/trackstat/query", store.handleTrackstatQuery)
	mux.HandleFunc("/api/v1/trackstat", store.handleTrackstatQuery)

	// --- Pages (same server serves front + back) ---
	web, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/trade" {
			http.ServeFileFS(w, r, web, "index.html")
			return
		}
		if r.URL.Path == "/trackstat" {
			http.ServeFileFS(w, r, web, "trackstat.html")
			return
		}
		// static files: /style.css etc.
		http.FileServerFS(web).ServeHTTP(w, r)
	})

	addr := fmt.Sprintf(":%d", port)
	log.Printf("wsrb listening on http://localhost:%d  (trade: /  trackstat: /trackstat)", port)
	log.Fatal(http.ListenAndServe(addr, mux))
}
