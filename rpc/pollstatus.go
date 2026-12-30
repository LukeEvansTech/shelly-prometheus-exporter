package rpc

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// pollStatusMetrics tells current readings from old ones. The label is the
// configured host, not the MAC, so that a device which was never reached has a
// series too.
type pollStatusMetrics struct {
	success     *prometheus.GaugeVec
	lastSuccess *prometheus.GaugeVec
}

var pollStatus *pollStatusMetrics

// RegisterPollStatusMetrics creates and registers the poll status metrics.
func RegisterPollStatusMetrics() {
	pollStatus = &pollStatusMetrics{
		success: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "device",
			Name:      "poll_success",
			Help:      "Whether the last poll of the device returned every reading (1) or not (0).",
		}, []string{"device_host"}),
		lastSuccess: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "device",
			Name:      "last_successful_poll_timestamp_seconds",
			Help:      "Unix time of the last poll of the device that returned every reading.",
		}, []string{"device_host"}),
	}

	prometheus.MustRegister(pollStatus.success, pollStatus.lastSuccess)
}

// record stores the outcome of one poll of host. A failed attempt to identify
// the device counts as a failed poll.
func (m *pollStatusMetrics) record(host string, err error) {
	if err != nil {
		m.success.WithLabelValues(host).Set(0)
		return
	}
	m.lastSuccess.WithLabelValues(host).Set(float64(time.Now().UnixMilli()) / 1000)
	m.success.WithLabelValues(host).Set(1)
}

// remove drops the series of a host that is no longer polled.
func (m *pollStatusMetrics) remove(host string) {
	m.success.DeleteLabelValues(host)
	m.lastSuccess.DeleteLabelValues(host)
}
