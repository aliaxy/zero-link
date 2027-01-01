package benchmark

import "time"

// The runner supplies this fixed M0 plan to k6 and verifies the resulting stream.
const (
	arrivalsPerSecond  = 100
	warmupSeconds      = 30
	measurementSeconds = 60
	sampleInterval     = 5 * time.Second
	warmupDuration     = warmupSeconds * time.Second
	loadDuration       = warmupDuration + measurementSeconds*time.Second
)

func scheduledPhase(seconds int) phase {
	return phase{Seconds: seconds, Scheduled: seconds * arrivalsPerSecond, Status: map[int]int{}}
}

// Use the scheduled slot for the phase. Host wall time can drift by a
// fraction of a millisecond across a boundary on a monotonic ticker.
func stageAt(elapsed time.Duration) string {
	if elapsed.Round(sampleInterval) < warmupDuration {
		return "warmup"
	}
	return "measurement"
}
