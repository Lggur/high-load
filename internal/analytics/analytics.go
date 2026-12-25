package analytics

import (
	"math"
	"time"
)

const Window = 50

type Metric struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

type Values struct {
	CPU float64 `json:"cpu"`
	RPS float64 `json:"rps"`
}

type Result struct {
	Revision  string    `json:"revision"`
	Samples   int       `json:"samples"`
	Timestamp time.Time `json:"timestamp"`
	Forecast  *Values   `json:"forecast,omitempty"`
	ZScore    *Values   `json:"z_score,omitempty"`
	Anomaly   bool      `json:"anomaly"`
}

func mean(samples []Metric) (mean Values) {
	for _, sample := range samples {
		mean.CPU += sample.CPU
		mean.RPS += sample.RPS
	}
	mean.CPU /= float64(len(samples))
	mean.RPS /= float64(len(samples))
	return mean
}

func zScore(value, average, deviation float64) float64 {
	if deviation == 0 {
		if value == average {
			return 0
		}
		return math.Copysign(math.MaxFloat64, value-average)
	}
	return (value - average) / deviation
}

func Analyze(samples []Metric, revision string) Result {
	result := Result{Revision: revision, Samples: len(samples)}
	if len(samples) == 0 {
		return result
	}
	latest := samples[len(samples)-1]
	result.Timestamp = latest.Timestamp
	if len(samples) >= Window {
		prediction := mean(samples[len(samples)-Window:])
		result.Forecast = &prediction
	}
	if len(samples) <= Window {
		return result
	}
	history := samples[len(samples)-Window-1 : len(samples)-1]
	average := mean(history)
	var cpuSquares, rpsSquares float64
	for _, sample := range history {
		cpuSquares += math.Pow(sample.CPU-average.CPU, 2)
		rpsSquares += math.Pow(sample.RPS-average.RPS, 2)
	}
	score := Values{
		CPU: zScore(latest.CPU, average.CPU, math.Sqrt(cpuSquares/Window)),
		RPS: zScore(latest.RPS, average.RPS, math.Sqrt(rpsSquares/Window)),
	}
	result.ZScore = &score
	result.Anomaly = math.Abs(score.CPU) > 2 || math.Abs(score.RPS) > 2
	return result
}
