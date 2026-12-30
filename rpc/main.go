package rpc

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	CoverGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Cover.GetStatus"
	ShellyGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetConfig"
	ShellyGetDeviceInfo "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetDeviceInfo"
	ShellyGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetStatus"
	SwitchGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetConfig"
	SwitchGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetStatus"
	WiFiGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/WiFi.GetStatus"
)

// DeviceManager manages registered devices. macs holds the host each MAC is
// pinned to. It lives in memory only, so a restart clears the pins.
type DeviceManager struct {
	mu      sync.Mutex
	devices map[string]*deviceWorker
	macs    map[string]string
}

type deviceWorker struct {
	cancel   context.CancelFunc
	done     chan struct{}
	stopping bool // guarded by DeviceManager.mu
}

// NewDeviceManager creates a new DeviceManager.
func NewDeviceManager() *DeviceManager {
	return &DeviceManager{
		devices: make(map[string]*deviceWorker),
		macs:    make(map[string]string),
	}
}

// RegisterDevice registers a device and starts its metrics update loop.
func (dm *DeviceManager) RegisterDevice(device *DeviceConfig, updateInterval time.Duration) {
	dm.mu.Lock()
	defer dm.mu.Unlock()

	if _, exists := dm.devices[device.Host]; exists {
		slog.Warn("Device already registered", slog.String("host", device.Host))
		return
	}

	slog.Info("Registering new device", slog.String("host", device.Host))

	apiClient := client.NewAPIClient(device.Host, device.Username, device.Password, 10*time.Second)
	apiClient.ExpectedDeviceID = device.ExpectedDeviceID
	ctx, cancel := context.WithCancel(context.Background())

	worker := &deviceWorker{cancel: cancel, done: make(chan struct{})}
	dm.devices[device.Host] = worker

	// Start fetching metrics periodically
	go func() {
		// Keep the host and its pin reserved until the final update returns.
		defer func() {
			dm.mu.Lock()
			defer dm.mu.Unlock()
			ShellyGetDeviceInfo.RemoveDeviceHost(device.Host)
			pollStatus.remove(device.Host)
			delete(dm.devices, device.Host)
			maps.DeleteFunc(dm.macs, func(_, owner string) bool { return owner == device.Host })
			close(worker.done)
		}()
		// Off the caller's goroutine, so a silent device cannot hold up the HTTP
		// server. A device that is down now is identified on a later tick.
		identified := dm.identify(ctx, apiClient, device) == nil

		ticker := time.NewTicker(updateInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				slog.Info("Stopping metrics update loop", slog.String("host", device.Host))
				return
			case <-ticker.C:
				// select picks at random when a tick and the cancel are both ready.
				if ctx.Err() != nil {
					return
				}
				if !identified {
					if dm.identify(ctx, apiClient, device) != nil {
						continue
					}
					identified = true
				}
				if ctx.Err() != nil {
					return
				}
				err := fetchAndUpdateMetrics(ctx, apiClient, device)
				if err != nil {
					slog.Error("Error fetching metrics", slog.Any("error", err), slog.String("host", device.Host))
				}
				pollStatus.record(device.Host, err)
			}
		}
	}()
}

// identify reads what the device is and which components it has. It logs a
// failure itself, since both callers just try again on the next tick.
func (dm *DeviceManager) identify(ctx context.Context, apiClient *client.APIClient, device *DeviceConfig) error {
	info, err := ShellyGetDeviceInfo.FetchDeviceInfo(ctx, apiClient)
	if err != nil {
		slog.Error("Failed to identify device (unreachable), will retry", slog.Any("error", err), slog.String("host", device.Host))
		pollStatus.record(device.Host, err)
		return err
	}

	if err := dm.pinMac(device, info.Mac); err != nil {
		slog.Error("Device identity refused, will retry", slog.Any("error", err), slog.String("host", device.Host))
		pollStatus.record(device.Host, err)
		return err
	}
	info.Mac = device.Mac
	ShellyGetDeviceInfo.ExportDeviceInfo(info)
	ShellyGetDeviceInfo.ExportDeviceHost(device.Mac, device.Host)

	// Discover available components from Shelly.GetStatus keys
	switchIDs, coverIDs, err := apiClient.DiscoverComponents(ctx, device.Mac)
	if err != nil {
		slog.Error("Failed to discover components, will retry", slog.Any("error", err), slog.String("host", device.Host))
		pollStatus.record(device.Host, err)
		return err
	}

	device.Type = info.App
	device.Profile = info.Profile
	device.SwitchIDs = switchIDs
	device.CoverIDs = coverIDs
	return nil
}

// pinMac keeps the first MAC a host reports as device.Mac. Later replies must
// carry the same one, and each MAC belongs to one host only.
func (dm *DeviceManager) pinMac(device *DeviceConfig, mac string) error {
	if device.Mac != "" {
		if err := client.CheckMac(device.Mac, mac); err != nil {
			return err
		}
		mac = device.Mac
	}
	if mac == "" {
		return errors.New("the device reported no MAC")
	}
	// Allow up to six hex pairs with separators. Keep device input out of errors.
	if len(mac) > 17 {
		return errors.New("the device reported an oversized MAC")
	}

	dm.mu.Lock()
	defer dm.mu.Unlock()
	if worker := dm.devices[device.Host]; worker != nil && worker.stopping {
		return context.Canceled
	}

	label := mac
	mac = strings.ToLower(mac)
	if host, pinned := dm.macs[mac]; pinned && host != device.Host {
		return fmt.Errorf("the reported MAC is already pinned to host %s", host)
	}
	dm.macs[mac] = device.Host
	device.Mac = label
	return nil
}

// DeregisterDevice stops the metrics update loop for a device and frees its
// MAC. A request in progress is cancelled, so a silent device does not hold it up.
func (dm *DeviceManager) DeregisterDevice(host string) {
	dm.mu.Lock()
	worker := dm.devices[host]
	if worker != nil {
		worker.stopping = true
		worker.cancel()
	}
	dm.mu.Unlock()
	if worker == nil {
		slog.Warn("Device not found", slog.String("host", host))
		return
	}
	<-worker.done
	slog.Info("Device deregistered", slog.String("host", host))
}

// DeregisterAll waits for all workers registered at the time of the call.
func (dm *DeviceManager) DeregisterAll() {
	dm.mu.Lock()
	workers := make([]*deviceWorker, 0, len(dm.devices))
	for _, worker := range dm.devices {
		worker.stopping = true
		worker.cancel()
		workers = append(workers, worker)
	}
	dm.mu.Unlock()
	for _, worker := range workers {
		<-worker.done
	}
	slog.Info("All devices deregistered")
}

// setComponents makes device poll the components it has now. A device that
// changes profile, for example from switch to cover, keeps its MAC but has other
// components; the series of those it no longer has are dropped.
func setComponents(device *DeviceConfig, switchIDs, coverIDs []int) {
	for _, id := range device.SwitchIDs {
		if !slices.Contains(switchIDs, id) {
			slog.Info("Switch is gone", slog.Int("switchID", id), slog.String("host", device.Host))
			SwitchGetStatus.RemoveSwitch(device.Mac, id)
			SwitchGetConfig.RemoveSwitch(device.Mac, id)
		}
	}
	for _, id := range device.CoverIDs {
		if !slices.Contains(coverIDs, id) {
			slog.Info("Cover is gone", slog.Int("coverID", id), slog.String("host", device.Host))
			CoverGetStatus.RemoveCover(device.Mac, id)
		}
	}
	device.SwitchIDs = switchIDs
	device.CoverIDs = coverIDs
}

// fetchAndUpdateMetrics fetches data from the API and updates Prometheus metrics.
func fetchAndUpdateMetrics(ctx context.Context, apiClient *client.APIClient, device *DeviceConfig) error {
	slog.Info("Fetching and updating metrics")

	err := ShellyGetDeviceInfo.UpdateShellyGetDeviceInfoMetrics(ctx, apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update device information metrics: %w", err)
	}

	switchIDs, coverIDs, err := ShellyGetStatus.UpdateShellyStatusMetrics(ctx, apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update device information metrics: %w", err)
	}
	setComponents(device, switchIDs, coverIDs)

	err = ShellyGetConfig.UpdateShellyGetConfigMetrics(ctx, apiClient, device.Mac)
	if err != nil {
		return fmt.Errorf("failed to update config metrics: %w", err)
	}

	slog.Debug("Device type:", slog.String("type", device.Type))

	for _, switchID := range device.SwitchIDs {
		if err := SwitchGetStatus.UpdateSwitchGetStatusMetrics(ctx, apiClient, switchID, device.Mac); err != nil {
			return fmt.Errorf("failed to update switch %d status metrics: %w", switchID, err)
		}
		if err := SwitchGetConfig.UpdateSwitchGetConfigMetrics(ctx, apiClient, switchID, device.Mac); err != nil {
			return fmt.Errorf("failed to update switch %d config metrics: %w", switchID, err)
		}
	}

	for _, coverID := range device.CoverIDs {
		if err := CoverGetStatus.UpdateCoverGetStatusMetrics(ctx, apiClient, coverID, device.Mac); err != nil {
			return fmt.Errorf("failed to update cover %d metrics: %w", coverID, err)
		}
	}

	if err := WiFiGetStatus.UpdateWiFiGetStatusMetrics(ctx, apiClient, device.Mac); err != nil {
		return fmt.Errorf("failed to update wifi metrics: %w", err)
	}

	slog.Info("Successfully updated metrics")
	return nil
}
