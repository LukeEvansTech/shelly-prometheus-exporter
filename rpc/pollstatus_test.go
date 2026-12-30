package rpc

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

// pollState reads the two series of a host. A series that does not exist reads
// as 0, like in the exposition of a new gauge.
func pollState(host string) (success, last float64) {
	return testutil.ToFloat64(pollStatus.success.WithLabelValues(host)),
		testutil.ToFloat64(pollStatus.lastSuccess.WithLabelValues(host))
}

// A failure partway through a poll shows as a failed poll and leaves the time
// of the last complete one alone, for that device only.
func TestPollStatusFollowsEachDevice(t *testing.T) {
	const wifi = "/rpc/WiFi.GetStatus" // the last call of a poll
	first, second := newFakeDevice(t, "AA30"), newFakeDevice(t, "AA31")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	start := float64(time.Now().Unix())
	for _, d := range []*fakeDevice{first, second} {
		dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)
	}
	complete := func(d *fakeDevice) func() bool {
		return func() bool { ok, _ := pollState(d.host); return ok == 1 }
	}
	eventually(t, "a complete poll of the first device", complete(first))
	eventually(t, "a complete poll of the second device", complete(second))

	body := first.bodies[wifi]
	first.set(wifi, "not json")
	eventually(t, "a failed poll", func() bool { return !complete(first)() })
	_, failedAt := pollState(first.host)
	if failedAt < start {
		t.Errorf("last success = %f, want the time of the complete poll", failedAt)
	}
	seen := first.count(wifi)
	eventually(t, "two more failed polls", func() bool { return first.count(wifi) >= seen+2 })
	if ok, last := pollState(first.host); ok != 0 || last != failedAt {
		t.Errorf("after more failures: success = %f, last success moved by %f", ok, last-failedAt)
	}
	_, before := pollState(second.host)
	eventually(t, "the second device to go on", func() bool {
		ok, last := pollState(second.host)
		return ok == 1 && last > before
	})

	first.set(wifi, body)
	eventually(t, "the recovery", func() bool {
		ok, last := pollState(first.host)
		return ok == 1 && last > failedAt
	})
}

// A device that was never reached has a series too, and none after removal.
func TestPollStatusOfADeviceThatNeverAnswers(t *testing.T) {
	d := newFakeDevice(t, "AA32")
	d.set("/rpc/Shelly.GetDeviceInfo", "not json")
	dm := NewDeviceManager()
	t.Cleanup(dm.DeregisterAll)
	successes := testutil.CollectAndCount(pollStatus.success)
	times := testutil.CollectAndCount(pollStatus.lastSuccess)

	dm.RegisterDevice(&DeviceConfig{Host: d.host}, 10*time.Millisecond)
	eventually(t, "the failed attempt to show", func() bool {
		return testutil.CollectAndCount(pollStatus.success) == successes+1
	})
	if n := testutil.CollectAndCount(pollStatus.lastSuccess); n != times {
		t.Errorf("%d last success series, want %d: there was no success", n, times)
	}

	dm.DeregisterDevice(d.host)
	if n := testutil.CollectAndCount(pollStatus.success); n != successes {
		t.Errorf("%d series after deregistration, want %d", n, successes)
	}
}
