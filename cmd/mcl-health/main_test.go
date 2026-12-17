package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheckAll(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusPartialContent)
		}
	}))
	defer ok.Close()
	headFallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusPartialContent)
	}))
	defer headFallback.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer bad.Close()

	results := checkAll(context.Background(), &http.Client{Timeout: time.Second}, []string{ok.URL, headFallback.URL, bad.URL})
	if len(results) != 3 {
		t.Fatalf("results = %+v", results)
	}
	if !results[0].OK || !results[1].OK || results[2].OK {
		t.Fatalf("results = %+v", results)
	}
	if results[2].Status != http.StatusInternalServerError {
		t.Fatalf("bad status = %d", results[2].Status)
	}
}
