package analytics

import (
	"math"
	"testing"
)

func TestForecastAndAnomalyUseDifferentWindows(t *testing.T) {
	samples := make([]Metric, Window, Window+1)
	for i := range samples {
		samples[i] = Metric{CPU: 50, RPS: 500}
	}
	warm := Analyze(samples, "50")
	if warm.Forecast == nil || warm.Forecast.CPU != 50 || warm.ZScore != nil || warm.Anomaly {
		t.Fatalf("Неверный результат после прогрева: %+v", warm)
	}
	result := Analyze(append(samples, Metric{CPU: 100, RPS: 500}), "51")
	if result.Forecast == nil || result.Forecast.CPU != 51 || result.Forecast.RPS != 500 {
		t.Fatalf("Прогноз должен учитывать последнее событие: %+v", result.Forecast)
	}
	if result.ZScore == nil || result.ZScore.CPU != math.MaxFloat64 || result.ZScore.RPS != 0 || !result.Anomaly {
		t.Fatalf("Отклонение от постоянного ряда должно считаться аномалией: %+v", result)
	}
}

func TestStrictZScoreThreshold(t *testing.T) {
	samples := make([]Metric, Window+1)
	for i := range Window {
		samples[i].CPU = 49 + 2*float64(i%2)
	}
	samples[Window].CPU = 52
	result := Analyze(samples, "")
	if result.ZScore.CPU != 2 || result.Anomaly {
		t.Fatalf("У порога 2 аномалия отсутствует: %+v", result)
	}
	samples[Window].CPU = 47.99
	if !Analyze(samples, "").Anomaly {
		t.Fatal("Отрицательное отклонение с модулем больше 2 должно обнаруживаться")
	}
}
