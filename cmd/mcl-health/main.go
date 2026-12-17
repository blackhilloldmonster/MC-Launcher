// Command mcl-health checks CDN endpoints used by the updater and metadata
// cache. It is intended for deployment smoke tests and scheduled checks.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type result struct {
	URL       string  `json:"url"`
	OK        bool    `json:"ok"`
	Status    int     `json:"status,omitempty"`
	LatencyMS float64 `json:"latencyMs"`
	Error     string  `json:"error,omitempty"`
}

type urlsFlag []string

func (u *urlsFlag) String() string { return strings.Join(*u, ",") }
func (u *urlsFlag) Set(value string) error {
	*u = append(*u, strings.TrimSpace(value))
	return nil
}

func main() {
	var urls urlsFlag
	flag.Var(&urls, "url", "URL to check (repeatable)")
	timeout := flag.Duration("timeout", 10*time.Second, "per-request timeout")
	asJSON := flag.Bool("json", false, "print JSON")
	flag.Parse()
	if len(urls) == 0 {
		fmt.Fprintln(os.Stderr, "at least one -url is required")
		os.Exit(2)
	}
	client := &http.Client{Timeout: *timeout}
	results := checkAll(context.Background(), client, urls)
	if *asJSON {
		data, _ := json.MarshalIndent(results, "", "  ")
		fmt.Println(string(data))
	} else {
		for _, r := range results {
			state := "OK"
			if !r.OK {
				state = "FAIL"
			}
			fmt.Printf("%-4s %6.1fms %3d %s", state, r.LatencyMS, r.Status, r.URL)
			if r.Error != "" {
				fmt.Printf(" (%s)", r.Error)
			}
			fmt.Println()
		}
	}
	for _, r := range results {
		if !r.OK {
			os.Exit(1)
		}
	}
}

func checkAll(ctx context.Context, client *http.Client, urls []string) []result {
	out := make([]result, 0, len(urls))
	for _, rawURL := range urls {
		out = append(out, checkOne(ctx, client, rawURL))
	}
	return out
}

func checkOne(ctx context.Context, client *http.Client, rawURL string) result {
	r := result{URL: rawURL}
	start := time.Now()
	status, err := request(ctx, client, http.MethodHead, rawURL)
	if err == nil && (status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented) {
		status, err = request(ctx, client, http.MethodGet, rawURL)
	}
	r.LatencyMS = float64(time.Since(start).Microseconds()) / 1000
	r.Status = status
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.OK = status >= 200 && status < 300
	return r
}

func request(ctx context.Context, client *http.Client, method, rawURL string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, err
	}
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	return resp.StatusCode, nil
}
