// Command uatspa is a throwaway UAT fixture for the v6.0 DOM-transport POC: a
// realistic single-page app with client-side routing, multiple AJAX forms, live
// JS validation, and dynamic DOM updates — i.e. "most real pages: forms with JS
// validation", the case the co-driver wants judged on a REAL POC. It runs the
// SPA's JS in whatever browser loads it; under GlassGate --transport dom that
// browser is the server-side Chromium, so every validation message / strength
// bar / AJAX result is a DOM mutation the DOM tier must mirror to the thin client.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"time"
)

//go:embed index.html
var indexHTML []byte

func main() {
	addr := flag.String("listen", "127.0.0.1:39655", "listen address")
	flag.Parse()
	mux := http.NewServeMux()
	mux.HandleFunc("/", index)
	mux.HandleFunc("/api/register", apiRegister)
	mux.HandleFunc("/api/contact", apiContact)
	mux.HandleFunc("/api/search", apiSearch)
	mux.HandleFunc("/api/stats", apiStats)
	fmt.Println("uatspa listening on", *addr)
	_ = http.ListenAndServe(*addr, mux)
}

func index(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func apiRegister(w http.ResponseWriter, r *http.Request) {
	time.Sleep(120 * time.Millisecond) // realistic server latency
	_ = r.ParseForm()
	errs := map[string]string{}
	u := strings.TrimSpace(r.FormValue("username"))
	e := strings.TrimSpace(r.FormValue("email"))
	p := r.FormValue("password")
	if len(u) < 3 {
		errs["username"] = "Username must be at least 3 characters."
	}
	if !strings.Contains(e, "@") || !strings.Contains(e, ".") {
		errs["email"] = "Enter a valid email address."
	}
	if len(p) < 8 {
		errs["password"] = "Password must be at least 8 characters."
	}
	if u == "admin" {
		errs["username"] = "That username is taken."
	}
	if len(errs) > 0 {
		writeJSON(w, map[string]any{"ok": false, "errors": errs})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "Welcome, " + u + "! Your account is created."})
}

func apiContact(w http.ResponseWriter, r *http.Request) {
	time.Sleep(90 * time.Millisecond)
	_ = r.ParseForm()
	msg := strings.TrimSpace(r.FormValue("message"))
	if len(msg) < 10 {
		writeJSON(w, map[string]any{"ok": false, "errors": map[string]string{"message": "Message must be at least 10 characters."}})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "ticket": fmt.Sprintf("TKT-%d", time.Now().Unix()%100000)})
}

var catalog = []struct{ Name, Cat string }{
	{"Wireless Keyboard", "Peripherals"}, {"27\" Monitor", "Displays"}, {"USB-C Hub", "Peripherals"},
	{"Mechanical Keyboard", "Peripherals"}, {"Laptop Stand", "Accessories"}, {"Webcam 1080p", "Peripherals"},
	{"Noise-Cancelling Headphones", "Audio"}, {"Desk Lamp", "Accessories"}, {"Ergonomic Mouse", "Peripherals"},
	{"4K Monitor", "Displays"}, {"Bluetooth Speaker", "Audio"}, {"Standing Desk", "Furniture"},
}

func apiSearch(w http.ResponseWriter, r *http.Request) {
	time.Sleep(70 * time.Millisecond)
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	out := []map[string]string{}
	for _, item := range catalog {
		if q == "" || strings.Contains(strings.ToLower(item.Name), q) || strings.Contains(strings.ToLower(item.Cat), q) {
			out = append(out, map[string]string{"name": item.Name, "cat": item.Cat})
		}
	}
	writeJSON(w, map[string]any{"ok": true, "results": out, "count": len(out)})
}

func apiStats(w http.ResponseWriter, r *http.Request) {
	time.Sleep(60 * time.Millisecond)
	now := time.Now()
	rows := []map[string]any{
		{"metric": "Active sessions", "value": 3 + now.Second()%7},
		{"metric": "Requests / min", "value": 120 + now.Second()*3},
		{"metric": "Error rate %", "value": now.Second() % 4},
		{"metric": "Avg latency ms", "value": 40 + now.Second()%25},
	}
	writeJSON(w, map[string]any{"ok": true, "rows": rows, "asOf": now.Format("15:04:05")})
}
