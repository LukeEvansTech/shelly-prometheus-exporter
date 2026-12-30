package SwitchGetConfig

import (
	"context"
	"fmt"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	"github.com/LukeEvansTech/shelly-prometheus-exporter/labelset"
	"github.com/prometheus/client_golang/prometheus"
)

type SwitchGetConfig struct {
	InitialState         *prometheus.GaugeVec
	AutoOn               *labelset.Gauge
	AutoOff              *labelset.Gauge
	RecoverVoltageErrors *prometheus.GaugeVec
	PowerLimit           *prometheus.GaugeVec
	VoltageLimit         *prometheus.GaugeVec
	CurrentLimit         *prometheus.GaugeVec
}

var metrics *SwitchGetConfig

func RegisterSwitchGetConfigMetrics() {
	metrics = &SwitchGetConfig{
		InitialState: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "initial_state",
			Help:      "Initial state of the switch after power loss",
		}, []string{"device_mac", "switch_id"}),
		AutoOn: labelset.New(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "auto_on",
			Help:      "Auto on behavior of switch",
		}, []string{"device_mac", "switch_id", "delay"})),
		AutoOff: labelset.New(prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "auto_off",
			Help:      "Auto off behavior of switch",
		}, []string{"device_mac", "switch_id", "delay"})),
		RecoverVoltageErrors: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "recover_volate_errors",
			Help:      "Behavior of switch after voltage errors",
		}, []string{"device_mac", "switch_id"}),
		PowerLimit: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "power_limit",
			Help:      "Power limit of switch in Watts",
		}, []string{"device_mac", "switch_id"}),
		VoltageLimit: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "voltage_limit",
			Help:      "Voltage limits of the switch",
		}, []string{"device_mac", "switch_id", "kind"}),
		CurrentLimit: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Namespace: "shelly",
			Subsystem: "switch",
			Name:      "current_limit",
			Help:      "Current limit in Amps",
		}, []string{"device_mac", "switch_id"}),
	}

	prometheus.MustRegister(
		metrics.InitialState,
		metrics.AutoOff,
		metrics.AutoOn,
		metrics.RecoverVoltageErrors,
		metrics.PowerLimit,
		metrics.VoltageLimit,
		metrics.CurrentLimit,
	)
}

func UpdateSwitchGetConfigMetrics(ctx context.Context, apiClient *client.APIClient, switchID int, deviceMac string) error {
	var config client.SwitchGetConfigResponse
	err := apiClient.FetchData(ctx, fmt.Sprintf("/rpc/Switch.GetConfig?id=%d", switchID), &config)
	if err != nil {
		return fmt.Errorf("error fetching config: %w", err)
	}

	metrics.UpdateMetrics(config, switchID, deviceMac)

	return nil
}

// UpdateMetrics labels the series with id, the switch that was asked for.
func (m *SwitchGetConfig) UpdateMetrics(status client.SwitchGetConfigResponse, id int, deviceMac string) {
	switchID := fmt.Sprintf("%d", id)

	switch state := status.InitialState; state {
	case "on":
		m.InitialState.WithLabelValues(deviceMac, switchID).Set(1)
	case "off":
		m.InitialState.WithLabelValues(deviceMac, switchID).Set(0)
	default:
		m.InitialState.WithLabelValues(deviceMac, switchID).Set(2)
	}

	key := deviceMac + "/" + switchID
	m.AutoOn.Set(key, boolToFloat64(status.AutoOn), deviceMac, switchID, fmt.Sprintf("%f", status.AutoOnDelay))
	m.AutoOff.Set(key, boolToFloat64(status.AutoOff), deviceMac, switchID, fmt.Sprintf("%f", status.AutoOffDelay))
	m.RecoverVoltageErrors.WithLabelValues(deviceMac, switchID).Set(boolToFloat64(status.AutorecoverVoltageErrors))
	m.PowerLimit.WithLabelValues(deviceMac, switchID).Set(float64(status.PowerLimit))
	m.VoltageLimit.WithLabelValues(deviceMac, switchID, "overvoltage").Set(float64(status.VoltageLimit))
	m.VoltageLimit.WithLabelValues(deviceMac, switchID, "undervoltage").Set(float64(status.UndervoltageLimit))
	m.CurrentLimit.WithLabelValues(deviceMac, switchID).Set(status.CurrentLimit)
}

// RemoveSwitch drops the series of a switch the device no longer has.
func RemoveSwitch(deviceMac string, id int) {
	labels := prometheus.Labels{"device_mac": deviceMac, "switch_id": fmt.Sprintf("%d", id)}
	metrics.InitialState.DeletePartialMatch(labels)
	metrics.AutoOn.DeletePartialMatch(labels)
	metrics.AutoOff.DeletePartialMatch(labels)
	metrics.RecoverVoltageErrors.DeletePartialMatch(labels)
	metrics.PowerLimit.DeletePartialMatch(labels)
	metrics.VoltageLimit.DeletePartialMatch(labels)
	metrics.CurrentLimit.DeletePartialMatch(labels)
}

func boolToFloat64(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
