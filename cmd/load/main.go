package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"
)

type observation struct {
	ms float64
	ok bool
}

func main() {
	url := flag.String("url", "http://127.0.0.1:8080/analyze", "Адрес для проверки")
	rate := flag.Int("rate", 1000, "Целевое число запросов в секунду")
	duration := flag.Duration("duration", 5*time.Minute, "Длительность подачи нагрузки")
	concurrency := flag.Int("workers", 64, "Число одновременных запросов")
	flag.Parse()
	if *rate <= 0 || *duration <= 0 || *concurrency <= 0 || *rate > 100000 {
		fmt.Fprintln(os.Stderr, "Недопустимые параметры нагрузки")
		os.Exit(2)
	}
	client := &http.Client{
		Timeout:       3 * time.Second,
		Transport:     &http.Transport{MaxIdleConns: *concurrency, MaxIdleConnsPerHost: *concurrency},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	jobs := make(chan time.Time, *concurrency)
	outcomes := make(chan observation, *concurrency)
	var workers sync.WaitGroup
	for range *concurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for planned := range jobs {
				request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, *url, nil)
				ok := false
				if err == nil {
					if response, err := client.Do(request); err == nil {
						_, readErr := io.Copy(io.Discard, response.Body)
						response.Body.Close()
						ok = readErr == nil && response.StatusCode == http.StatusOK
					}
				}
				outcomes <- observation{ms: time.Since(planned).Seconds() * 1000, ok: ok}
			}
		}()
	}
	var latencies []float64
	var succeeded int
	var totalMS float64
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for outcome := range outcomes {
			if outcome.ok {
				succeeded++
			}
			latencies = append(latencies, outcome.ms)
			totalMS += outcome.ms
		}
	}()
	start := time.Now()
	plannedCount := int(duration.Seconds() * float64(*rate))
	interval := time.Second / time.Duration(*rate)
	dropped := 0
	for i := range plannedCount {
		planned := start.Add(time.Duration(i) * interval)
		if delay := time.Until(planned); delay > 0 {
			time.Sleep(delay)
		}
		if time.Since(start) >= *duration {
			dropped += plannedCount - i
			break
		}
		select {
		case jobs <- planned:
		default:
			dropped++
		}
	}
	close(jobs)
	workers.Wait()
	elapsed := max(time.Since(start), *duration)
	close(outcomes)
	<-collected
	slices.Sort(latencies)
	var p95, mean float64
	if n := len(latencies); n > 0 {
		p95 = latencies[(95*n+99)/100-1]
		mean = totalMS / float64(n)
	}
	report := struct {
		Duration  float64 `json:"duration_s"`
		Target    int     `json:"target_rps"`
		Requests  int     `json:"requests"`
		Dropped   int     `json:"dropped"`
		Succeeded int     `json:"succeeded"`
		RPS       float64 `json:"actual_rps"`
		Success   float64 `json:"success_pct"`
		Mean      float64 `json:"mean_ms"`
		P95       float64 `json:"p95_ms"`
	}{elapsed.Seconds(), *rate, len(latencies), dropped, succeeded, float64(len(latencies)) / elapsed.Seconds(),
		100 * float64(succeeded) / float64(max(plannedCount, 1)), mean, p95}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось вывести замеры:", err)
		os.Exit(1)
	}
}
