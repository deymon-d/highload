package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	_ "net/http/pprof"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
)

const window = 50

type event struct {
	Timestamp int64    `json:"timestamp"`
	CPU       *float64 `json:"cpu"`
	RPS       *float64 `json:"rps"`
}

type result struct {
	History  int     `json:"history"`
	Forecast float64 `json:"forecast"`
	Sigma    float64 `json:"sigma"`
	Anomaly  bool    `json:"anomaly"`
}

func analyze(previous []float64, x float64) result {
	if len(previous) > window {
		previous = previous[len(previous)-window:]
	}
	r := result{History: len(previous)}
	if len(previous) == 0 {
		return r
	}
	var sum, m2 float64
	for _, v := range previous {
		sum += v - previous[0]
	}
	r.Forecast = previous[0] + sum/float64(len(previous))
	for _, v := range previous {
		delta := v - r.Forecast
		m2 += delta * delta
	}
	r.Sigma = math.Sqrt(m2 / float64(len(previous)))
	r.Anomaly = len(previous) == window && math.Abs(x-r.Forecast) > 2*r.Sigma
	return r
}

var (
	events    = promauto.NewCounter(prometheus.CounterOpts{Name: "stream_events_total", Help: "Accepted observations."})
	anomalies = promauto.NewCounter(prometheus.CounterOpts{Name: "stream_anomalies_total", Help: "Observations outside two sigma."})
	failures  = promauto.NewCounter(prometheus.CounterOpts{Name: "stream_errors_total", Help: "Rejected or failed requests."})
	hits      = promauto.NewCounter(prometheus.CounterOpts{Name: "stream_cache_hits_total", Help: "Summary served from cache."})
	latency   = promauto.NewHistogram(prometheus.HistogramOpts{Name: "stream_duration_seconds", Help: "Duration of POST /analyze.", Buckets: []float64{.00025, .0005, .001, .002, .003, .005, .01, .02, .03, .05, .1, .25, .5, 1}})
)

var appendEvent = redis.NewScript(`
local before=redis.call('LRANGE',KEYS[1],-50,-1)
redis.call('RPUSH',KEYS[1],ARGV[1])
redis.call('LTRIM',KEYS[1],-1000,-1)
redis.call('DEL',KEYS[2])
return before`)

const historyKey = "stream:history"
const cacheKey = "stream:summary"

type job struct {
	history []float64
	current float64
	reply   chan result
}

type service struct {
	db    *redis.Client
	queue chan job
}

func (s *service) worker() {
	for j := range s.queue {
		r := analyze(j.history, j.current)
		events.Inc()
		if r.Anomaly {
			anomalies.Inc()
		}
		j.reply <- r
	}
}

func reject(w http.ResponseWriter, code int) {
	failures.Inc()
	http.Error(w, http.StatusText(code), code)
}

func values(raw []string) ([]float64, error) {
	a := make([]float64, len(raw))
	for i, x := range raw {
		n, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil, err
		}
		a[i] = n
	}
	return a, nil
}

func (s *service) ingest(w http.ResponseWriter, r *http.Request) {
	timer := prometheus.NewTimer(latency)
	defer timer.ObserveDuration()
	var e event
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(&struct{}{}) != io.EOF || e.Timestamp <= 0 || e.CPU == nil || *e.CPU < 0 || *e.CPU > 100 || e.RPS == nil || *e.RPS < 0 || *e.RPS > 1e12 {
		reject(w, 400)
		return
	}
	rows, err := appendEvent.Run(r.Context(), s.db, []string{historyKey, cacheKey}, *e.RPS).StringSlice()
	if err != nil {
		reject(w, 503)
		return
	}
	data, err := values(rows)
	if err != nil {
		reject(w, 500)
		return
	}
	reply := make(chan result, 1)
	s.queue <- job{data, *e.RPS, reply}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(<-reply)
}

type summary struct {
	Count int     `json:"count"`
	Mean  float64 `json:"mean"`
	P95   float64 `json:"p95"`
}

func summarize(a []float64) summary {
	if len(a) == 0 {
		return summary{}
	}
	var total float64
	for _, v := range a {
		total += v
	}
	sort.Float64s(a)
	return summary{len(a), total / float64(len(a)), a[int(math.Ceil(.95*float64(len(a))))-1]}
}

func (s *service) report(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	bypass := r.URL.Query().Get("cache") == "off"
	var out []byte
	state := "MISS"
	if bypass {
		state = "BYPASS"
	} else {
		b, err := s.db.Get(ctx, cacheKey).Bytes()
		if err == nil {
			hits.Inc()
			out = b
			state = "HIT"
		}
	}
	if out == nil {
		err := s.db.Watch(ctx, func(tx *redis.Tx) error {
			raw, err := tx.LRange(ctx, historyKey, 0, -1).Result()
			if err != nil {
				return err
			}
			data, err := values(raw)
			if err != nil {
				return err
			}
			out, err = json.Marshal(summarize(data))
			if err != nil || bypass {
				return err
			}
			_, err = tx.TxPipelined(ctx, func(p redis.Pipeliner) error {
				p.Set(ctx, cacheKey, out, 30*time.Second)
				return nil
			})
			if errors.Is(err, redis.TxFailedErr) {
				return nil
			}
			return err
		}, historyKey)
		if err != nil {
			reject(w, 503)
			return
		}
	}
	w.Header().Set("X-Cache", state)
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /analyze", s.ingest)
	mux.HandleFunc("GET /analyze", s.report)
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if s.db.Ping(ctx).Err() != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	})
	return mux
}

func main() {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	db := redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1, ReadTimeout: time.Second, WriteTimeout: time.Second})
	s := service{db, make(chan job, 128)}
	for i := 0; i < 4; i++ {
		go s.worker()
	}
	go func() {
		log.Print(http.ListenAndServe("127.0.0.1:6060", nil))
	}()
	server := &http.Server{Addr: ":8080", Handler: s.routes(), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 60 * time.Second}
	log.Fatal(server.ListenAndServe())
}
