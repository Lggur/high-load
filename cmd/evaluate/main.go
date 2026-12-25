package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"time"

	"highload/internal/analytics"
)

type evaluation struct {
	Seed              int64   `json:"seed"`
	Samples           int     `json:"samples"`
	Anomalies         int     `json:"anomalies"`
	TruePositive      int     `json:"true_positive"`
	FalsePositive     int     `json:"false_positive"`
	Normal            int     `json:"normal"`
	CPUMape           float64 `json:"cpu_mape_pct"`
	RPSMape           float64 `json:"rps_mape_pct"`
	Recall            float64 `json:"recall_pct"`
	FalsePositiveRate float64 `json:"false_positive_rate_pct"`
	CPUZero           int     `json:"cpu_zero"`
	RPSZero           int     `json:"rps_zero"`
}

func main() {
	stats := evaluation{Seed: 42, Samples: 1000}
	random := rand.New(rand.NewSource(stats.Seed))
	history := make([]analytics.Metric, 0, analytics.Window+1)
	var cpuCount, rpsCount int
	for i := range stats.Samples {
		baseline := math.Sin(2 * math.Pi * float64(i) / 200)
		sample := analytics.Metric{Timestamp: time.Unix(int64(i+1), 0).UTC(),
			CPU: 50 + 1.2*baseline + .6*(2*random.Float64()-1),
			RPS: 500 + 12*baseline + 6*(2*random.Float64()-1),
		}
		anomalous := i >= 60 && i <= 948 && (i-60)%37 == 0
		if anomalous {
			sample.CPU += 39
			sample.RPS += 390
		}
		if forecast := analytics.Analyze(history, "").Forecast; forecast != nil {
			if sample.CPU != 0 {
				stats.CPUMape += math.Abs((forecast.CPU - sample.CPU) / sample.CPU)
				cpuCount++
			} else {
				stats.CPUZero++
			}
			if sample.RPS != 0 {
				stats.RPSMape += math.Abs((forecast.RPS - sample.RPS) / sample.RPS)
				rpsCount++
			} else {
				stats.RPSZero++
			}
		}
		if len(history) > analytics.Window {
			copy(history, history[1:])
			history = history[:analytics.Window]
		}
		history = append(history, sample)
		result := analytics.Analyze(history, "")
		if result.ZScore == nil {
			continue
		}
		if anomalous {
			stats.Anomalies++
			if result.Anomaly {
				stats.TruePositive++
			}
		} else {
			stats.Normal++
			if result.Anomaly {
				stats.FalsePositive++
			}
		}
	}
	stats.CPUMape *= 100 / float64(cpuCount)
	stats.RPSMape *= 100 / float64(rpsCount)
	stats.Recall = 100 * float64(stats.TruePositive) / float64(stats.Anomalies)
	stats.FalsePositiveRate = 100 * float64(stats.FalsePositive) / float64(stats.Normal)
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(stats); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось вывести результаты:", err)
		os.Exit(1)
	}
	if stats.CPUMape >= 30 || stats.RPSMape >= 30 || stats.Recall < 70 || stats.FalsePositiveRate >= 10 {
		fmt.Fprintln(os.Stderr, "Пороги проверки аналитики не достигнуты")
		os.Exit(1)
	}
}
