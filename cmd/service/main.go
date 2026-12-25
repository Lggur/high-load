package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"highload/internal/analytics"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

var appendMetric = redis.NewScript(`
redis.call('RPUSH', KEYS[1], ARGV[1])
redis.call('LTRIM', KEYS[1], -51, -1)
redis.call('INCR', KEYS[2])
return {redis.call('GET', KEYS[2]), redis.call('LRANGE', KEYS[1], 0, -1)}
`)

var readWindow = redis.NewScript(`
return {redis.call('GET', KEYS[2]) or '0', redis.call('LRANGE', KEYS[1], 0, -1)}
`)

var windowKeys = []string{"highload:window", "highload:revision"}

type job struct {
	rows     []any
	revision string
	result   chan calculation
}

type calculation struct {
	result analytics.Result
	err    error
}

type service struct {
	db          *redis.Client
	cache       bool
	jobs        chan job
	anomalies   prometheus.Counter
	requests    *prometheus.CounterVec
	latency     *prometheus.HistogramVec
	cacheAccess *prometheus.CounterVec
}

func worker(jobs <-chan job) {
	for task := range jobs {
		samples := make([]analytics.Metric, len(task.rows))
		var err error
		for i, row := range task.rows {
			if err = json.Unmarshal([]byte(row.(string)), &samples[i]); err != nil {
				break
			}
		}
		task.result <- calculation{result: analytics.Analyze(samples, task.revision), err: err}
	}
}

func (s *service) compute(ctx context.Context, snapshot []any) (analytics.Result, error) {
	task := job{rows: snapshot[1].([]any), revision: snapshot[0].(string), result: make(chan calculation, 1)}
	select {
	case s.jobs <- task:
	case <-ctx.Done():
		return analytics.Result{}, ctx.Err()
	}
	select {
	case result := <-task.result:
		return result.result, result.err
	case <-ctx.Done():
		return analytics.Result{}, ctx.Err()
	}
}

func (s *service) ingest(w http.ResponseWriter, r *http.Request) int {
	var input struct {
		Timestamp time.Time `json:"timestamp"`
		CPU       *float64  `json:"cpu"`
		RPS       *float64  `json:"rps"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		input.Timestamp.IsZero() || input.CPU == nil || input.RPS == nil ||
		*input.CPU < 0 || *input.CPU > 100 || *input.RPS < 0 || *input.RPS > 1e12 {
		return replyError(w, http.StatusBadRequest, "Ожидаются timestamp в формате RFC 3339, cpu от 0 до 100 и rps от 0 до 10¹²")
	}
	sample, _ := json.Marshal(analytics.Metric{Timestamp: input.Timestamp, CPU: *input.CPU, RPS: *input.RPS})
	snapshot, err := appendMetric.Run(r.Context(), s.db, windowKeys, sample).Slice()
	if err != nil {
		return replyError(w, http.StatusServiceUnavailable, "Не удалось записать метрику")
	}
	result, err := s.compute(r.Context(), snapshot)
	if err != nil {
		return replyError(w, http.StatusServiceUnavailable, "Не удалось обработать метрику")
	}
	if result.Anomaly {
		s.anomalies.Inc()
	}
	body, _ := json.Marshal(result)
	return replyJSON(w, http.StatusAccepted, body)
}

func (s *service) analyze(w http.ResponseWriter, r *http.Request) int {
	ctx := r.Context()
	var revision, key string
	if s.cache {
		var err error
		revision, err = s.db.Get(ctx, windowKeys[1]).Result()
		if errors.Is(err, redis.Nil) {
			revision = "0"
		}
		if err == nil || errors.Is(err, redis.Nil) {
			key = "highload:analysis:" + revision
			payload, cacheErr := s.db.Get(ctx, key).Bytes()
			if cacheErr == nil {
				s.cacheAccess.WithLabelValues("hit").Inc()
				return replyJSON(w, http.StatusOK, payload)
			}
			if errors.Is(cacheErr, redis.Nil) {
				s.cacheAccess.WithLabelValues("miss").Inc()
			} else {
				s.cacheAccess.WithLabelValues("error").Inc()
			}
		} else {
			s.cacheAccess.WithLabelValues("error").Inc()
		}
	}
	snapshot, err := readWindow.Run(ctx, s.db, windowKeys).Slice()
	if err != nil {
		return replyError(w, http.StatusServiceUnavailable, "Не удалось прочитать окно событий")
	}
	result, err := s.compute(ctx, snapshot)
	if err != nil {
		return replyError(w, http.StatusServiceUnavailable, "Не удалось вычислить результат")
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return replyError(w, http.StatusInternalServerError, "Не удалось подготовить ответ")
	}
	if s.cache && s.db.Set(ctx, "highload:analysis:"+result.Revision, payload, time.Minute).Err() != nil {
		s.cacheAccess.WithLabelValues("error").Inc()
	}
	return replyJSON(w, http.StatusOK, payload)
}

func replyError(w http.ResponseWriter, status int, message string) int {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return replyJSON(w, status, payload)
}

func replyJSON(w http.ResponseWriter, status int, payload []byte) int {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
	return status
}

func (s *service) track(route string, handler func(http.ResponseWriter, *http.Request) int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		status := handler(w, r.WithContext(ctx))
		s.requests.WithLabelValues(route, fmt.Sprint(status)).Inc()
		s.latency.WithLabelValues(route).Observe(time.Since(start).Seconds())
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func run() error {
	db := redis.NewClient(&redis.Options{
		Addr:                  env("REDIS_ADDR", "127.0.0.1:6379"),
		MaxRetries:            -1,
		ContextTimeoutEnabled: true,
	})
	defer db.Close()
	registry := prometheus.NewRegistry()
	s := &service{
		db: db, cache: env("CACHE_ENABLED", "true") == "true", jobs: make(chan job, 128),
		anomalies:   prometheus.NewCounter(prometheus.CounterOpts{Name: "highload_anomalies_total", Help: "Количество обнаруженных аномальных событий."}),
		requests:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "highload_requests_total", Help: "Количество запросов аналитики и приёма."}, []string{"route", "status"}),
		latency:     prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "highload_request_duration_seconds", Help: "Длительность обработки HTTP-запроса.", Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2}}, []string{"route"}),
		cacheAccess: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "highload_cache_total", Help: "Обращения к Redis за кэшированным результатом."}, []string{"result"}),
	}
	registry.MustRegister(s.anomalies, s.requests, s.latency, s.cacheAccess)
	for range min(runtime.GOMAXPROCS(0), 8) {
		go worker(s.jobs)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /metrics", s.track("ingest", s.ingest))
	mux.HandleFunc("GET /analyze", s.track("analyze", s.analyze))
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if db.Ping(ctx).Err() != nil {
			replyError(w, http.StatusServiceUnavailable, "Redis недоступен")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Addr: env("HTTP_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: time.Minute}
	if addr := os.Getenv("PPROF_ADDR"); addr != "" {
		debug := http.NewServeMux()
		debug.HandleFunc("GET /debug/pprof/", pprof.Index)
		debug.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
		debug.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
		profiler := &http.Server{Addr: addr, Handler: debug, ReadHeaderTimeout: 3 * time.Second}
		defer profiler.Close()
		go func() {
			if err := profiler.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("Ошибка сервера профилирования: %v", err)
			}
		}()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Printf("HTTP-сервис запущен на %s, кэш включён: %t", server.Addr, s.cache)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	if err := run(); err != nil {
		log.Fatalf("Ошибка HTTP-сервиса: %v", err)
	}
}
