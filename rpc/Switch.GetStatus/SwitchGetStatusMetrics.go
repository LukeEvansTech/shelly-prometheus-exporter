package SwitchGetStatus

import (
	"context"
	"fmt"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	"github.com/prometheus/client_golang/prometheus"
)

type SwitchGetStatusMetrics struct {
	State       *prometheus.GaugeVec
	APower      *prometheus.GaugeVec
	Voltage     *prometheus.GaugeVec
	Current     *prometheus.GaugeVec
	Freq        *prometheus.GaugeVec
	Energy      *prometheus.GaugeVec
	Temperature *prometheus.GaugeVec
}

var metrics *SwitchGetStatusMetrics

func RegisterSwitchGetStatusMetrics() {
	metrics = &SwitchGetStatusMetrics{
		State: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "state",
			Help:      "Describes the current state the switch is in",
		}, []string{"device_mac", "switch_id"}),
		APower: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "power",
			Help:      "Active power of the switch in Watts",
		}, []string{"device_mac", "switch_id"}),
		Voltage: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "voltage",
			Help:      "Present power in Volts",
		}, []string{"device_mac", "switch_id"}),
		Current: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "current",
			Help:      "Current draw by the switch in amps",
		}, []string{"device_mac", "switch_id"}),
		Freq: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "frequency",
			Help:      "Current input frequency of the power source in Hz.",
		}, []string{"device_mac", "switch_id"}),
		Energy: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "energy",
			Help:      "Total consumption of the switch in Wh",
		}, []string{"device_mac", "switch_id"}),
		Temperature: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "temperature",
			Help:      "Temperature of the shelly device in C or F",
		}, []string{"device_mac", "switch_id", "temperature_unit"}),
	}

	prometheus.MustRegister(
		metrics.State,
		metrics.APower,
		metrics.Voltage,
		metrics.Current,
		metrics.Freq,
		metrics.Energy,
		metrics.Temperature,
	)
}

func UpdateSwitchGetStatusMetrics(ctx context.Context, apiClient *client.APIClient, switchID int, deviceMac string) error {
	var config client.SwitchGetStatusResponse
	err := apiClient.FetchData(ctx, fmt.Sprintf("/rpc/Switch.GetStatus?id=%d", switchID), &config)
	if err != nil {
		return fmt.Errorf("error fetching config: %w", err)
	}

	metrics.UpdateMetrics(config, switchID, deviceMac)

	return nil
}

// UpdateMetrics labels the series with id, the switch that was asked for.
func (m *SwitchGetStatusMetrics) UpdateMetrics(status client.SwitchGetStatusResponse, id int, deviceMac string) {
	switchID := fmt.Sprintf("%d", id)

	m.State.WithLabelValues(deviceMac, switchID).Set(boolToFloat64(status.Output))
	m.APower.WithLabelValues(deviceMac, switchID).Set(status.Apower)
	m.Voltage.WithLabelValues(deviceMac, switchID).Set(status.Voltage)
	m.Current.WithLabelValues(deviceMac, switchID).Set(status.Current)
	m.Freq.WithLabelValues(deviceMac, switchID).Set(status.Freq)
	m.Energy.WithLabelValues(deviceMac, switchID).Set(status.Aenergy.Total)
	m.Temperature.WithLabelValues(deviceMac, switchID, "dC").Set(status.Temperature.TC)
	m.Temperature.WithLabelValues(deviceMac, switchID, "dF").Set(status.Temperature.TF)
}

// RemoveSwitch drops the series of a switch the device no longer has.
func RemoveSwitch(deviceMac string, id int) {
	labels := prometheus.Labels{"device_mac": deviceMac, "switch_id": fmt.Sprintf("%d", id)}
	metrics.State.DeletePartialMatch(labels)
	metrics.APower.DeletePartialMatch(labels)
	metrics.Voltage.DeletePartialMatch(labels)
	metrics.Current.DeletePartialMatch(labels)
	metrics.Freq.DeletePartialMatch(labels)
	metrics.Energy.DeletePartialMatch(labels)
	metrics.Temperature.DeletePartialMatch(labels)
}

func boolToFloat64(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
