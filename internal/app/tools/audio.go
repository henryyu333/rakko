package tools

// Headphone notices: a Bluetooth audio device appearing in CoreAudio's
// output list says 已连接 (with battery levels when the system reports them),
// and its removal says 已断开. CoreAudio needs no permission and no Bluetooth
// prompt; the levels come from `system_profiler SPBluetoothDataType -json`,
// which reads the same public report System Information shows. The lookup is
// a subprocess, so it runs off the main thread and fills the notice in when
// it answers.

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"

	"rakko/internal/platform"
)

const audioPollInterval = time.Second

// AudioSeams are the device list, the battery lookup and the main-thread
// hand-off; tests replace them so no CoreAudio and no system_profiler run.
type AudioSeams struct {
	List     func() []platform.AudioOutput
	Battery  func(name string) []platform.BatteryLevel
	Dispatch func(func())
}

func (s AudioSeams) withDefaults() AudioSeams {
	if s.List == nil {
		s.List = platform.OutputDevices
	}
	if s.Battery == nil {
		s.Battery = platform.HeadphoneBatteries
	}
	if s.Dispatch == nil {
		s.Dispatch = mygo.RunOnMain
	}
	return s
}

// Audio posts the headphone connection notices.
type Audio struct {
	host  Host
	seams AudioSeams

	next time.Time

	seeded bool
	known  map[string]string // UID → name
	order  []string          // UIDs in the order they appeared
	// gen makes each connection's token unique; connGen is the same counter
	// kept per device UID, so one device's answer is judged against its own
	// connection and never against a sibling that appeared in the same poll.
	gen     int
	connGen map[string]int
}

// NewAudio wires the headphone notices into the shell.
func NewAudio(host Host, seams AudioSeams) *Audio {
	return &Audio{host: host, seams: seams.withDefaults(),
		known: map[string]string{}, connGen: map[string]int{}}
}

func (m *Audio) Tick(now time.Time) {
	if now.Before(m.next) {
		return
	}
	m.next = now.Add(audioPollInterval)
	if m.connGen == nil {
		m.connGen = map[string]int{}
	}
	devs := m.seams.List()
	if devs == nil {
		return // CoreAudio unavailable: never treat that as "all gone"
	}
	cur := make(map[string]string)
	var order []string
	for _, d := range devs {
		if !d.Bluetooth {
			continue
		}
		key := d.UID
		if key == "" {
			key = d.Name
		}
		if _, seen := cur[key]; seen {
			continue
		}
		cur[key] = d.Name
		order = append(order, key)
	}
	if !m.seeded {
		m.seeded = true
		m.known, m.order = cur, order
		return
	}
	// Removals first, in the order the devices had: an AirPods pair that
	// reconnects under a new UID still reads as disconnect then connect.
	for _, key := range m.order {
		if _, ok := cur[key]; ok {
			continue
		}
		name := m.known[key]
		if name == "" {
			continue
		}
		delete(m.connGen, key) // a lookup still in flight can no longer land
		m.host.LiveHeadsetOff(name, now)
	}
	for _, key := range order {
		if _, ok := m.known[key]; ok {
			continue
		}
		name := cur[key]
		m.gen++
		gen := m.gen
		m.connGen[key] = gen
		token := fmt.Sprintf("%s#%d", key, gen)
		m.host.LiveHeadset(name, token, now)
		m.lookupBattery(key, name, token, gen)
	}
	m.known, m.order = cur, order
}

// lookupBattery fills the notice in when system_profiler answers. A late
// answer is judged against that device's own connection generation: two
// devices appearing in one poll each keep their answer, a reconnected device
// invalidates only its own earlier lookup.
func (m *Audio) lookupBattery(uid, name, token string, gen int) {
	list, dispatch := m.seams.Battery, m.seams.Dispatch
	go func() {
		levels := list(name)
		if len(levels) == 0 {
			return
		}
		dispatch(func() {
			if m.host.Quitting() || m.connGen[uid] != gen {
				return
			}
			m.host.LiveHeadsetLevels(token, levels)
		})
	}()
}

// NextTick is the next audio-device scan.
func (m *Audio) NextTick(now time.Time) time.Time {
	if m.next.IsZero() {
		return now
	}
	return m.next
}
