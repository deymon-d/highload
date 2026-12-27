package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"time"
)

type sample struct {
	elapsed time.Duration
	second  int
	status  int
	anomaly bool
	hit     bool
}

func main() {
	rate := flag.Int("rps", 500, "scheduled requests per second")
	seconds := flag.Int("seconds", 300, "duration in seconds")
	mode := flag.String("mode", "post", "post, hit or bypass")
	flag.Parse()
	if *rate < 1 || *rate > 5000 || *seconds < 1 || *seconds > 600 {
		panic("invalid duration or rate")
	}
	method, url := "POST", "http://127.0.0.1:8080/analyze"
	switch *mode {
	case "post":
	case "hit":
		method = "GET"
	case "bypass":
		method = "GET"
		url += "?cache=off"
	default:
		panic("unknown mode")
	}
	rng := rand.New(rand.NewSource(42))
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 128, MaxConnsPerHost: 128}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	n := *rate * *seconds
	samples := make(chan sample, n)
	limit := make(chan struct{}, 128)
	start := time.Now()
	fmt.Printf("start=%s mode=%s target_rps=%d seconds=%d\n", start.UTC().Format(time.RFC3339Nano), *mode, *rate, *seconds)
	for i := 0; i < n; i++ {
		planned := start.Add(time.Duration(i) * time.Second / time.Duration(*rate))
		time.Sleep(time.Until(planned))
		limit <- struct{}{}
		var body []byte
		if method == "POST" {
			x := 500 + 40*math.Sin(float64(i)/160) + 20*rng.NormFloat64()
			if i%500 == 499 {
				x += 180
			}
			body = []byte(fmt.Sprintf(`{"timestamp":%d,"cpu":%.1f,"rps":%.2f}`, time.Now().UnixMilli(), x/10, x))
		}
		go func() {
			defer func() { <-limit }()
			req, _ := http.NewRequest(method, url, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			t := time.Now()
			resp, err := client.Do(req)
			var s sample
			s.second = int(t.Sub(start) / time.Second)
			if err == nil {
				b, e := io.ReadAll(resp.Body)
				resp.Body.Close()
				s.elapsed = time.Since(t)
				var data struct {
					Anomaly bool
					History *int
					Count   *int
				}
				if e == nil && json.Unmarshal(b, &data) == nil && (method == "POST" && data.History != nil || method == "GET" && data.Count != nil) {
					s.status = resp.StatusCode
				}
				s.anomaly = data.Anomaly
				s.hit = resp.Header.Get("X-Cache") == "HIT"
			} else {
				s.elapsed = time.Since(t)
			}
			samples <- s
		}()
	}
	good := make([]int, *seconds)
	var total time.Duration
	var bad, anomalies, hits int
	var times []time.Duration
	for i := 0; i < n; i++ {
		s := <-samples
		if s.status != 200 {
			bad++
		} else if s.second < len(good) {
			good[s.second]++
		}
		if s.hit {
			hits++
		}
		if s.anomaly {
			anomalies++
		}
		times = append(times, s.elapsed)
		total += s.elapsed
	}
	time.Sleep(time.Until(start.Add(time.Duration(*seconds) * time.Second)))
	dt := time.Since(start).Seconds()
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	p := func(q float64) float64 { return float64(times[int(math.Ceil(q*float64(n)))-1]) / 1e6 }
	fmt.Printf("end=%s elapsed_s=%.4f\n", time.Now().UTC().Format(time.RFC3339Nano), dt)
	fmt.Printf("requests=%d ok=%d errors=%d success_rps=%.3f\n", n, n-bad, bad, float64(n-bad)/dt)
	fmt.Printf("ms mean=%.4f p50=%.3f p95=%.3f p99=%.3f max=%.3f\n", float64(total)/1e6/float64(n), p(.5), p(.95), p(.99), p(1))
	fmt.Printf("anomalies=%d cache_hits=%d\n", anomalies, hits)
	active := 0
	for _, n := range good {
		if n > 0 {
			active++
		}
	}
	fmt.Printf("seconds_with_success=%d/%d\n", active, *seconds)
	if bad > 0 {
		os.Exit(1)
	}
}
