package main

import (
	"math"
	"math/rand"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuality(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	var history []float64
	var correct, tp, fp, tn, fn int
	var ape, mae float64
	const n = 10000
	for i := 0; i < n+window; i++ {
		x := 500 + 40*math.Sin(float64(i)/160) + rng.NormFloat64()*20
		spike := i >= window && rng.Float64() < 0.02
		if spike {
			x += 180
		}
		if i >= window {
			r := analyze(history, x)
			diff := math.Abs(r.Forecast - x)
			mae += diff
			ape += diff / x
			if diff/x <= .10 {
				correct++
			}
			switch {
			case spike && r.Anomaly:
				tp++
			case spike:
				fn++
			case r.Anomaly:
				fp++
			default:
				tn++
			}
		}
		history = append(history, x)
	}
	accuracy := float64(correct) / n
	fpr := float64(fp) / float64(fp+tn)
	recall := float64(tp) / float64(tp+fn)
	t.Logf("seed=42 warmup=50 scored=%d within10=%d (%.2f%%)", n, correct, 100*accuracy)
	t.Logf("MAE=%.2f RPS  MAPE=%.2f%%", mae/n, 100*ape/n)
	t.Logf("TP=%d FP=%d TN=%d FN=%d", tp, fp, tn, fn)
	t.Logf("FPR=%.2f%% recall=%.2f%% precision=%.2f%%", 100*fpr, 100*recall, 100*float64(tp)/float64(tp+fp))
	if accuracy <= .70 || fpr >= .10 || recall < .90 {
		t.Fail()
	}
}

func TestWindow(t *testing.T) {
	data := make([]float64, 51)
	data[0] = 1000
	for i := 1; i < len(data); i++ {
		data[i] = float64(i%2) * 2
	}
	r := analyze(data, 3)
	if r.History != 50 || math.Abs(r.Forecast-1) > 1e-10 || math.Abs(r.Sigma-1) > 1e-10 || r.Anomaly {
		t.Fatal(r)
	}
	if !analyze(data, 3.01).Anomaly || analyze(data[:49], 9000).Anomaly {
		t.Fail()
	}
	flat := make([]float64, 50)
	if analyze(flat, 0).Anomaly || !analyze(flat, 1).Anomaly {
		t.Fail()
	}
}

func TestInvalid(t *testing.T) {
	mux := (&service{}).routes()
	for _, body := range []string{"{}", `{"timestamp":1,"cpu":101,"rps":1}`, `{"timestamp":1,"cpu":5,"rps":-1}`, `{"timestamp":1,"cpu":5,"rps":8}{}`, "{"} {
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, httptest.NewRequest("POST", "/analyze", strings.NewReader(body)))
		if rr.Code != 400 {
			t.Fatalf("%s: %d", body, rr.Code)
		}
	}
}

func TestSummary(t *testing.T) {
	data := make([]float64, 1000)
	for i := range data {
		data[i] = float64(1000 - i)
	}
	if got := summarize(data); got != (summary{1000, 500.5, 950}) {
		t.Fatal(got)
	}
}
