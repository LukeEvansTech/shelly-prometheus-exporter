package rpc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/client"
	CoverGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Cover.GetStatus"
	ShellyGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetConfig"
	ShellyGetDeviceInfo "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetDeviceInfo"
	ShellyGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Shelly.GetStatus"
	SwitchGetConfig "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetConfig"
	SwitchGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/Switch.GetStatus"
	WiFiGetStatus "github.com/LukeEvansTech/shelly-prometheus-exporter/rpc/WiFi.GetStatus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func TestMain(m *testing.M) {
	ShellyGetConfig.RegisterShellyGetConfigMetrics()
	ShellyGetStatus.RegisterShellyGetStatusMetrics()
	ShellyGetDeviceInfo.RegisterShellyGetDeviceInfoMetrics()
	CoverGetStatus.RegisterCoverGetStatusMetrics()
	SwitchGetStatus.RegisterSwitchGetStatusMetrics()
	SwitchGetConfig.RegisterSwitchGetConfigMetrics()
	WiFiGetStatus.RegisterWiFiGetStatusMetrics()
	RegisterPollStatusMetrics()
	os.Exit(m.Run())
}

// fakeDevice answers the RPC calls the exporter makes. Its MAC goes into every
// reply, so tests in this package do not share series.
type fakeDevice struct {
	mu     sync.Mutex
	bodies map[string]string
	hits   map[string]int
	host   string
}

func newFakeDevice(t *testing.T, mac string) *fakeDevice {
	t.Helper()
	d := &fakeDevice{hits: map[string]int{}, bodies: map[string]string{
		"/rpc/Shelly.GetDeviceInfo": `{"id": "dev", "mac": "` + mac + `", "app": "Plus2PM", "auth_en": true}`,
		"/rpc/Shelly.GetStatus": `{"switch:0": {}, "cover:1": {},
			"sys": {"mac": "` + mac + `", "uptime": 42, "ram_free": 10, "ram_size": 20},
			"wifi": {"rssi": -61, "ssid": null, "sta_ip": null}}`,
		"/rpc/Shelly.GetConfig":      `{"sys": {"device": {"mac": "` + mac + `"}}, "cloud": {"enable": true}, "ble": {"enable": false}}`,
		"/rpc/Switch.GetStatus?id=0": `{"id": 0, "output": true, "apower": 12.5, "aenergy": {"total": 99.5}, "temperature": {"tC": 40, "tF": 104}}`,
		"/rpc/Switch.GetConfig?id=0": `{"id": 0, "initial_state": "on", "auto_on": true, "auto_on_delay": 60, "voltage_limit": 280, "undervoltage_limit": 90}`,
		"/rpc/Cover.GetStatus?id=1":  `{"id": 1, "state": "open", "current_pos": 100, "pos_control": true}`,
		"/rpc/WiFi.GetStatus":        `{"status": "got ip", "ssid": "home", "sta_ip": "192.0.2.7", "rssi": -61}`,
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		uri := r.URL.RequestURI()
		d.hits[uri]++
		body, ok := d.bodies[uri]
		if !ok {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	d.host = strings.TrimPrefix(srv.URL, "http://")
	return d
}

func (d *fakeDevice) set(uri, body string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bodies[uri] = body
}

func (d *fakeDevice) count(uri string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hits[uri]
}

// scrape returns the lines /metrics serves for one device.
func scrape(mac string) string {
	rec := httptest.NewRecorder()
	promhttp.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/metrics", nil))
	var out []string
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if strings.Contains(line, `device_mac="`+mac+`"`) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func poll(t *testing.T, d *fakeDevice, mac string) error {
	t.Helper()
	c := client.NewAPIClient(d.host, "", "", time.Second)
	return fetchAndUpdateMetrics(t.Context(), c, &DeviceConfig{Mac: mac, SwitchIDs: []int{0}, CoverIDs: []int{1}})
}

func TestPollExportsEveryReading(t *testing.T) {
	const mac = "AA01"
	d := newFakeDevice(t, mac)
	if err := poll(t, d, mac); err != nil {
		t.Fatal(err)
	}

	got := scrape(mac)
	for _, want := range []string{
		`shelly_device_auth{device_mac="AA01"} 1`,
		`shelly_device_cloud{device_mac="AA01"} 1`,
		`shelly_device_ble{device_mac="AA01"} 0`,
		`shelly_system_uptime{device_mac="AA01"} 42`,
		`shelly_system_ram{device_mac="AA01",kind="free"} 10`,
		`shelly_system_ram{device_mac="AA01",kind="max"} 20`,
		`shelly_system_wifi_rssi{device_mac="AA01",ssid="",sta_ip=""} -61`,
		`shelly_switch_state{device_mac="AA01",switch_id="0"} 1`,
		`shelly_switch_power{device_mac="AA01",switch_id="0"} 12.5`,
		`shelly_switch_energy{device_mac="AA01",switch_id="0"} 99.5`,
		`shelly_switch_temperature{device_mac="AA01",switch_id="0",temperature_unit="dC"} 40`,
		`shelly_switch_temperature{device_mac="AA01",switch_id="0",temperature_unit="dF"} 104`,
		`shelly_switch_initial_state{device_mac="AA01",switch_id="0"} 1`,
		`shelly_switch_voltage_limit{device_mac="AA01",kind="overvoltage",switch_id="0"} 280`,
		`shelly_switch_voltage_limit{device_mac="AA01",kind="undervoltage",switch_id="0"} 90`,
		`shelly_cover_position{cover_id="1",device_mac="AA01"} 100`,
		`shelly_cover_pos_control{cover_id="1",device_mac="AA01"} 1`,
		`shelly_wifi_status{device_mac="AA01",ip="192.0.2.7",status="got ip"} 1`,
		`shelly_wifi_rssi{device_mac="AA01"} -61`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if t.Failed() {
		t.Log(got)
	}
}

func TestCoverStates(t *testing.T) {
	const mac = "AA02"
	d := newFakeDevice(t, mac)
	for state, want := range map[string]string{
		"closed": "0", "open": "1", "opening": "2", "closing": "2", "calibrating": "2", "stopped": "3", "new-state": "-1",
	} {
		d.set("/rpc/Cover.GetStatus?id=1", `{"id": 1, "state": "`+state+`"}`)
		if err := poll(t, d, mac); err != nil {
			t.Fatal(err)
		}
		if line := `shelly_cover_state{cover_id="1",device_mac="AA02"} ` + want + "\n"; !strings.Contains(scrape(mac), line) {
			t.Errorf("state %q: want %s", state, line)
		}
	}
}

func TestPollReportsEachFailedCall(t *testing.T) {
	const mac = "AA03"
	for _, uri := range []string{
		"/rpc/Shelly.GetDeviceInfo", "/rpc/Shelly.GetStatus", "/rpc/Shelly.GetConfig", "/rpc/Switch.GetStatus?id=0",
		"/rpc/Switch.GetConfig?id=0", "/rpc/Cover.GetStatus?id=1", "/rpc/WiFi.GetStatus",
	} {
		d := newFakeDevice(t, mac)
		d.set(uri, "not json")
		if err := poll(t, d, mac); err == nil {
			t.Errorf("%s: want an error", uri)
		}
	}
}

// eventually waits for a background poll to make ok true.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRegisterDevicePollsUntilDeregistered(t *testing.T) {
	const wifi = "/rpc/WiFi.GetStatus" // the last call of a poll
	d := newFakeDevice(t, "AA04")
	dm := NewDeviceManager()
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)

	eventually(t, "two polls", func() bool { return d.count(wifi) >= 2 })
	if want := `shelly_switch_state{device_mac="AA04",switch_id="0"} 1`; !strings.Contains(scrape("AA04"), want) {
		t.Errorf("missing %s", want)
	}

	infoCalls := func() int { return d.count("/rpc/Shelly.GetDeviceInfo") }
	dm.DeregisterDevice(d.host)
	time.Sleep(50 * time.Millisecond) // let a poll that had already started finish
	before := infoCalls()
	time.Sleep(50 * time.Millisecond)
	if after := infoCalls(); after != before {
		t.Errorf("still polling after DeregisterDevice: %d more calls", after-before)
	}
}

// Deregistration cancels the request in progress: it does not wait for a silent
// device, and the MAC is free for another host.
func TestDeregisterCancelsARequestInProgress(t *testing.T) {
	const info, wifi = "/rpc/Shelly.GetDeviceInfo", "/rpc/WiFi.GetStatus"
	for _, tc := range []struct {
		name, mac, silent string
		all               bool
	}{
		{name: "identification", mac: "CC21", silent: info},
		{name: "identification, all", mac: "CC23", silent: info, all: true},
		{name: "poll", mac: "CC24", silent: wifi},
		{name: "poll, all", mac: "CC25", silent: wifi, all: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDevice(t, tc.mac)
			started := make(chan struct{})
			once := sync.OnceFunc(func() { close(started) })
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.silent {
					d.mu.Lock()
					defer d.mu.Unlock()
					_, _ = w.Write([]byte(d.bodies[r.URL.RequestURI()]))
					return
				}
				once()
				<-r.Context().Done() // answers nothing until the exporter gives up
			}))
			t.Cleanup(srv.Close)
			dm := NewDeviceManager()
			host := strings.TrimPrefix(srv.URL, "http://")
			dm.RegisterDevice(&DeviceConfig{Host: host}, 10*time.Millisecond)
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("the request did not start")
			}

			begin := time.Now()
			if tc.all {
				dm.DeregisterAll()
			} else {
				dm.DeregisterDevice(host)
			}
			// The client itself gives up after ten seconds.
			if took := time.Since(begin); took > 5*time.Second {
				t.Errorf("deregistration took %s", took)
			}
			if err := dm.pinMac(&DeviceConfig{Host: "other"}, tc.mac); err != nil {
				t.Error(err)
			}
		})
	}
}

// A reply can be complete just before the cancel. It must not pin the MAC.
func TestLateReplyDoesNotPinTheMac(t *testing.T) {
	const mac = "CC26"
	dm := NewDeviceManager()
	dm.devices["host"] = &deviceWorker{stopping: true}
	device := &DeviceConfig{Host: "host"}
	if err := dm.pinMac(device, mac); err == nil || device.Mac != "" {
		t.Fatalf("err = %v, device.Mac = %q, want a refusal and no pin", err, device.Mac)
	}
	if err := dm.pinMac(&DeviceConfig{Host: "other"}, mac); err != nil {
		t.Error(err)
	}
}

func TestRegisterDeviceIgnoresADuplicateHost(t *testing.T) {
	d := newFakeDevice(t, "AA05")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, time.Hour)
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, time.Hour)

	eventually(t, "the device to be identified", func() bool { return d.count("/rpc/Shelly.GetStatus") > 0 })
	time.Sleep(50 * time.Millisecond) // time for a second loop to show itself
	if n := d.count("/rpc/Shelly.GetDeviceInfo"); n != 1 {
		t.Errorf("device identified %d times, want 1", n)
	}
}

// The delay is a label, so changing it must replace the series, not add one.
func TestChangedAutoDelayLeavesOneSeries(t *testing.T) {
	const mac = "AA06"
	d := newFakeDevice(t, mac)
	for _, delay := range []string{"60", "90"} {
		d.set("/rpc/Switch.GetConfig?id=0", `{"id": 0, "auto_on": true, "auto_on_delay": `+delay+`, "auto_off": true, "auto_off_delay": `+delay+`}`)
		if err := poll(t, d, mac); err != nil {
			t.Fatal(err)
		}
	}

	got := scrape(mac)
	for _, name := range []string{"shelly_switch_auto_on{", "shelly_switch_auto_off{"} {
		if n := strings.Count(got, name); n != 1 {
			t.Errorf("%d series of %s, want 1", n, name)
		}
		if want := name + `delay="90.000000",device_mac="AA06",switch_id="0"} 1`; !strings.Contains(got, want) {
			t.Errorf("missing %s", want)
		}
	}
}

// After a power cut the exporter is often up before the plugs are.
func TestDeviceThatIsDownAtStartIsPickedUpLater(t *testing.T) {
	d := newFakeDevice(t, "AA07")
	const status = "/rpc/Shelly.GetStatus" // the second of the two start-up calls
	body := d.bodies[status]
	d.set(status, "not ready")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)
	eventually(t, "a failed attempt", func() bool { return d.count(status) > 0 })

	d.set(status, body)
	eventually(t, "a poll that reaches the switch", func() bool { return d.count("/rpc/Switch.GetStatus?id=0") > 0 })
}

// main registers every device before it serves /metrics and /health.
func TestSilentDeviceDoesNotHoldUpStart(t *testing.T) {
	d := newFakeDevice(t, "AA08")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)

	d.mu.Lock() // the fake device accepts the connection but does not answer
	start := time.Now()
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, time.Hour)
	took := time.Since(start)
	d.mu.Unlock()

	if took > 5*time.Second {
		t.Errorf("RegisterDevice waited %s for a silent device", took)
	}
}

// Dashboards and alert rules depend on these names and labels.
func TestDeviceKeepsItsSeries(t *testing.T) {
	d := newFakeDevice(t, "AA09")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)
	eventually(t, "two polls", func() bool { return d.count("/rpc/WiFi.GetStatus") >= 2 })

	var got []string
	for _, line := range strings.Split(strings.TrimSpace(scrape("AA09")), "\n") {
		got = append(got, line[:strings.LastIndex(line, " ")]) // drop the value
	}
	want := []string{
		`shelly_device_info{app="Plus2PM",device_id="dev",device_mac="AA09",device_name="",fw_version="",model=""}`,
		`shelly_device_host_info{device_host="` + d.host + `",device_mac="AA09"}`,
		`shelly_device_auth{device_mac="AA09"}`,
		`shelly_device_ble{device_mac="AA09"}`,
		`shelly_device_cloud{device_mac="AA09"}`,
		`shelly_device_cloud_server{device_mac="AA09",server=""}`,
		`shelly_device_eth{device_mac="AA09"}`,
		`shelly_device_eth_ipv4_mode{device_mac="AA09",mode=""}`,
		`shelly_device_wifi_ap{device_mac="AA09"}`,
		`shelly_device_wifi_sta{device_mac="AA09"}`,
		`shelly_device_wifi_roaming_rssi_threshold{device_mac="AA09"}`,
		`shelly_system_uptime{device_mac="AA09"}`,
		`shelly_system_ram{device_mac="AA09",kind="free"}`,
		`shelly_system_ram{device_mac="AA09",kind="max"}`,
		`shelly_system_fs{device_mac="AA09",kind="free"}`,
		`shelly_system_fs{device_mac="AA09",kind="max"}`,
		`shelly_system_wifi_rssi{device_mac="AA09",ssid="",sta_ip=""}`,
		`shelly_switch_state{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_power{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_voltage{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_current{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_frequency{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_energy{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_temperature{device_mac="AA09",switch_id="0",temperature_unit="dC"}`,
		`shelly_switch_temperature{device_mac="AA09",switch_id="0",temperature_unit="dF"}`,
		`shelly_switch_initial_state{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_auto_on{delay="60.000000",device_mac="AA09",switch_id="0"}`,
		`shelly_switch_auto_off{delay="0.000000",device_mac="AA09",switch_id="0"}`,
		`shelly_switch_recover_volate_errors{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_power_limit{device_mac="AA09",switch_id="0"}`,
		`shelly_switch_voltage_limit{device_mac="AA09",kind="overvoltage",switch_id="0"}`,
		`shelly_switch_voltage_limit{device_mac="AA09",kind="undervoltage",switch_id="0"}`,
		`shelly_switch_current_limit{device_mac="AA09",switch_id="0"}`,
		`shelly_cover_state{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_power{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_voltage{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_current{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_powerfactor{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_frequency{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_energy{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_temperature{cover_id="1",device_mac="AA09",temperature_unit="dC"}`,
		`shelly_cover_temperature{cover_id="1",device_mac="AA09",temperature_unit="dF"}`,
		`shelly_cover_pos_control{cover_id="1",device_mac="AA09"}`,
		`shelly_cover_position{cover_id="1",device_mac="AA09"}`,
		`shelly_wifi_status{device_mac="AA09",ip="192.0.2.7",status="got ip"}`,
		`shelly_wifi_ssid{device_mac="AA09",ssid="home"}`,
		`shelly_wifi_rssi{device_mac="AA09"}`,
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("series changed\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// hostInfo returns the host info lines /metrics serves for one device.
func hostInfo(mac string) []string {
	var out []string
	for _, line := range strings.Split(scrape(mac), "\n") {
		if strings.HasPrefix(line, "shelly_device_host_info{") {
			out = append(out, line)
		}
	}
	return out
}

func hostInfoLine(host, mac string) string {
	return `shelly_device_host_info{device_host="` + host + `",device_mac="` + mac + `"} 1`
}

// The series follows the registration: one per device while it is polled, none
// after it, and the next host to own the MAC gets its own.
func TestHostInfoFollowsTheRegistration(t *testing.T) {
	const mac, info = "AA14", "/rpc/Shelly.GetDeviceInfo"
	first, second := newFakeDevice(t, mac), newFakeDevice(t, mac)
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)

	dm.RegisterDevice(&DeviceConfig{Host: first.host}, 10*time.Millisecond)
	eventually(t, "two polls", func() bool { return first.count("/rpc/WiFi.GetStatus") >= 2 })
	dm.RegisterDevice(&DeviceConfig{Host: second.host}, 10*time.Millisecond)
	eventually(t, "two attempts on the second host", func() bool { return second.count(info) >= 2 })
	if got, want := hostInfo(mac), []string{hostInfoLine(first.host, mac)}; !slices.Equal(got, want) {
		t.Errorf("while polled: got %v, want %v", got, want)
	}

	dm.DeregisterDevice(first.host)
	want := []string{hostInfoLine(second.host, mac)}
	eventually(t, "the second host to replace the first", func() bool { return slices.Equal(hostInfo(mac), want) })

	dm.DeregisterAll()
	if got := hostInfo(mac); len(got) != 0 {
		t.Errorf("after deregistration: got %v, want none", got)
	}
}

// A host whose replies carry a new MAC every time still has one series.
func TestHostInfoDoesNotGrowWithReportedMacs(t *testing.T) {
	const mac, info = "AA15", "/rpc/Shelly.GetDeviceInfo"
	d := newFakeDevice(t, mac)
	t.Cleanup(func() { ShellyGetDeviceInfo.RemoveDeviceHost(d.host) })
	dm := NewDeviceManager()
	c := client.NewAPIClient(d.host, "", "", time.Second)
	device := &DeviceConfig{Host: d.host}
	if err := dm.identify(t.Context(), c, device); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"BB15", "BC15", "BD15"} {
		d.set(info, `{"mac": "`+other+`"}`)
		if err := dm.identify(t.Context(), c, device); err == nil {
			t.Errorf("accepted %s", other)
		}
		if got := hostInfo(other); len(got) != 0 {
			t.Errorf("unexpected series: %v", got)
		}
	}
	if got, want := hostInfo(mac), []string{hostInfoLine(d.host, mac)}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMacCaseKeepsOneOwnerAndOneLabel(t *testing.T) {
	const first, later = "Aa13", "aA13"
	d := newFakeDevice(t, first)
	dm := NewDeviceManager()
	c := client.NewAPIClient(d.host, "", "", time.Second)
	device := &DeviceConfig{Host: d.host}
	if err := dm.identify(t.Context(), c, device); err != nil {
		t.Fatal(err)
	}
	if err := dm.pinMac(&DeviceConfig{Host: "other"}, later); err == nil {
		t.Fatal("accepted another owner with a different spelling")
	}
	for _, uri := range []string{"/rpc/Shelly.GetDeviceInfo", "/rpc/Shelly.GetStatus", "/rpc/Shelly.GetConfig"} {
		d.set(uri, strings.ReplaceAll(d.bodies[uri], first, later))
	}
	if err := dm.identify(t.Context(), c, device); err != nil {
		t.Fatal(err)
	}
	if err := fetchAndUpdateMetrics(t.Context(), c, device); err != nil {
		t.Fatal(err)
	}
	if device.Mac != first || strings.TrimSpace(scrape(later)) != "" {
		t.Error("case change split device labels")
	}
	for _, name := range []string{"shelly_device_auth", "shelly_system_uptime", "shelly_device_cloud"} {
		if !strings.Contains(scrape(first), name+"{") {
			t.Errorf("missing %s under the original label", name)
		}
	}
}

func TestPinMac(t *testing.T) {
	for _, tc := range []struct {
		name, pinned, reported, want string
		ok                           bool
	}{
		{name: "first MAC is kept", reported: "CC01", want: "CC01", ok: true},
		{name: "same MAC again", pinned: "CC01", reported: "CC01", want: "CC01", ok: true},
		{name: "a different MAC", pinned: "CC01", reported: "CC02", want: "CC01"},
		{name: "no MAC at first", reported: "", want: ""},
		{name: "no MAC later", pinned: "CC01", reported: "", want: "CC01"},
		{name: "MAC of another host", reported: "CC09", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dm := NewDeviceManager()
			if err := dm.pinMac(&DeviceConfig{Host: "other"}, "CC09"); err != nil {
				t.Fatal(err)
			}
			device := &DeviceConfig{Host: "host"}
			if tc.pinned != "" {
				if err := dm.pinMac(device, tc.pinned); err != nil {
					t.Fatal(err)
				}
			}
			if err := dm.pinMac(device, tc.reported); (err == nil) != tc.ok {
				t.Errorf("err = %v, want ok = %v", err, tc.ok)
			}
			if device.Mac != tc.want {
				t.Errorf("device.Mac = %q, want %q", device.Mac, tc.want)
			}
		})
	}
}

func TestIdentifyChecksStatusBeforeSavingComponents(t *testing.T) {
	const mac, status = "AA20", "/rpc/Shelly.GetStatus"
	d := newFakeDevice(t, mac)
	good := d.bodies[status]
	dm := NewDeviceManager()
	c := client.NewAPIClient(d.host, "", "", time.Second)
	device := &DeviceConfig{Host: d.host}
	for _, body := range []string{
		`{"sys":{"mac":"BB20"},"switch:8":{},"cover:9":{}}`,
		`{"sys":{},"switch:8":{}}`,
		`{"cover:9":{}}`,
	} {
		d.set(status, body)
		if err := dm.identify(t.Context(), c, device); err == nil {
			t.Fatal("accepted status without the pinned identity")
		}
		if len(device.SwitchIDs)+len(device.CoverIDs) != 0 {
			t.Fatal("saved components from a rejected reply")
		}
	}
	d.set(status, good)
	if err := dm.identify(t.Context(), c, device); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(device.SwitchIDs, []int{0}) || !slices.Equal(device.CoverIDs, []int{1}) {
		t.Fatalf("unexpected components after retry: %v %v", device.SwitchIDs, device.CoverIDs)
	}
}

func TestPollRefusesAReplyWithADifferentMac(t *testing.T) {
	const mac, other = "AA10", "BB10"
	for _, uri := range []string{"/rpc/Shelly.GetDeviceInfo", "/rpc/Shelly.GetStatus", "/rpc/Shelly.GetConfig"} {
		t.Run(uri, func(t *testing.T) {
			d := newFakeDevice(t, mac)
			d.set(uri, strings.ReplaceAll(d.bodies[uri], mac, other))
			if err := poll(t, d, mac); err == nil {
				t.Error("want an error")
			}
			if got := strings.TrimSpace(scrape(other)); got != "" {
				t.Errorf("unexpected series:\n%s", got)
			}
		})
	}
}

func TestMacErrorsOmitDeviceValues(t *testing.T) {
	dm := NewDeviceManager()
	device := &DeviceConfig{Host: "first"}
	long := strings.Repeat("x", 4096)
	if err := dm.pinMac(device, long); err == nil || len(err.Error()) > 128 || device.Mac != "" {
		t.Fatal("expected a short error and no pin")
	}
	const mac = "CC22"
	if err := dm.pinMac(device, mac); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		client.CheckMac(mac, long),
		dm.pinMac(&DeviceConfig{Host: "other"}, mac),
	} {
		if err == nil || len(err.Error()) > 128 || strings.Contains(err.Error(), mac) {
			t.Error("expected a short error without the identifier")
		}
	}
}

func TestComponentIDIsTheOneAskedFor(t *testing.T) {
	const mac = "AA11"
	d := newFakeDevice(t, mac)
	d.set("/rpc/Switch.GetStatus?id=0", `{"id": 7, "output": true}`)
	d.set("/rpc/Switch.GetConfig?id=0", `{"id": 7, "initial_state": "on"}`)
	d.set("/rpc/Cover.GetStatus?id=1", `{"id": 7, "state": "open"}`)
	if err := poll(t, d, mac); err != nil {
		t.Fatal(err)
	}

	got := scrape(mac)
	for _, want := range []string{
		`shelly_switch_state{device_mac="AA11",switch_id="0"} 1`,
		`shelly_switch_initial_state{device_mac="AA11",switch_id="0"} 1`,
		`shelly_cover_state{cover_id="1",device_mac="AA11"} 1`,
	} {
		if !strings.Contains(got, want+"\n") {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(got, `_id="7"`) {
		t.Errorf("series with an id that was not asked for:\n%s", got)
	}
}

func TestOneMacBelongsToOneHost(t *testing.T) {
	const info, status = "/rpc/Shelly.GetDeviceInfo", "/rpc/Shelly.GetStatus"
	first, second := newFakeDevice(t, "AA12"), newFakeDevice(t, "AA12")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)

	original := &DeviceConfig{Host: first.host}
	dm.RegisterDevice(original, time.Hour)
	eventually(t, "the first host to be identified", func() bool { return first.count(status) > 0 })
	dm.RegisterDevice(&DeviceConfig{Host: second.host}, 10*time.Millisecond)
	eventually(t, "two attempts on the second host", func() bool { return second.count(info) >= 2 })
	if n := second.count(status); n != 0 {
		t.Errorf("second host polled %d times, want 0", n)
	}

	dm.DeregisterDevice(first.host)
	eventually(t, "the second host to be identified", func() bool { return second.count(status) > 0 })

	before := first.count(status)
	dm.RegisterDevice(original, 10*time.Millisecond)
	eventually(t, "another attempt with the retained config", func() bool { return first.count(info) >= 3 })
	if first.count(status) != before {
		t.Error("retained config took the second host's MAC")
	}
}

// A device that changes from the switch to the cover profile keeps its MAC. Its
// new component is polled and the old one leaves no series behind.
func TestChangedProfileIsPickedUp(t *testing.T) {
	const mac = "AA40"
	const status, oldSwitch, newCover = "/rpc/Shelly.GetStatus", "/rpc/Switch.GetStatus?id=0", "/rpc/Cover.GetStatus?id=0"
	d := newFakeDevice(t, mac)
	reply := func(component string) string {
		return `{"` + component + `": {}, "sys": {"mac": "` + mac + `", "uptime": 1}, "wifi": {"rssi": -61}}`
	}
	d.set(status, reply("switch:0"))
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)
	eventually(t, "the switch series", func() bool { return strings.Contains(scrape(mac), "shelly_switch_auto_on{") })

	d.mu.Lock() // the profile changes between two calls, not between two set calls
	d.bodies[status] = reply("cover:0")
	d.bodies[newCover] = `{"id": 0, "state": "open", "current_pos": 70}`
	delete(d.bodies, oldSwitch)
	delete(d.bodies, "/rpc/Switch.GetConfig?id=0")
	d.mu.Unlock()

	eventually(t, "the cover series", func() bool {
		return strings.Contains(scrape(mac), `shelly_cover_position{cover_id="0",device_mac="AA40"} 70`)
	})
	if got := scrape(mac); strings.Contains(got, "shelly_switch_") {
		t.Errorf("series of the old switch are still served:\n%s", got)
	}
	switchCalls, polls := d.count(oldSwitch), d.count("/rpc/WiFi.GetStatus")
	eventually(t, "two more complete polls", func() bool { return d.count("/rpc/WiFi.GetStatus") >= polls+2 })
	if n := d.count(oldSwitch); n != switchCalls {
		t.Errorf("the old switch was asked for %d more times", n-switchCalls)
	}
}

// One component going away leaves the others of the same device alone, and it
// can come back.
func TestOnlyTheMissingSwitchIsDropped(t *testing.T) {
	const mac, status = "AA41", "/rpc/Shelly.GetStatus"
	d := newFakeDevice(t, mac)
	both := `{"switch:0": {}, "switch:1": {}, "sys": {"mac": "` + mac + `"}}`
	d.set(status, both)
	d.set("/rpc/Switch.GetStatus?id=1", `{"id": 1, "output": true}`)
	d.set("/rpc/Switch.GetConfig?id=1", `{"id": 1, "auto_on": true, "auto_on_delay": 5}`)
	c := client.NewAPIClient(d.host, "", "", time.Second)
	device := &DeviceConfig{Host: d.host, Mac: mac}
	check := func(first, second bool) {
		t.Helper()
		if err := fetchAndUpdateMetrics(t.Context(), c, device); err != nil {
			t.Fatal(err)
		}
		got := scrape(mac)
		for id, want := range map[string]bool{"0": first, "1": second} {
			for _, name := range []string{"shelly_switch_state{", "shelly_switch_auto_on{"} {
				found := slices.ContainsFunc(strings.Split(got, "\n"), func(line string) bool {
					return strings.HasPrefix(line, name) && strings.Contains(line, `switch_id="`+id+`"`)
				})
				if found != want {
					t.Errorf("%s switch %s: served = %v, want %v", name, id, found, want)
				}
			}
		}
	}
	check(true, true)
	d.set(status, `{"switch:0": {}, "sys": {"mac": "`+mac+`"}}`)
	check(true, false)
	d.set(status, both)
	check(true, true)
}
