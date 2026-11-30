package opus

import "testing"

// Values must match thirdparty/opus/include/opus_defines.h exactly so that
// packets and CTL values remain interoperable with the C library.

func TestApplicationValues(t *testing.T) {
	checks := []struct {
		got  Application
		want int
	}{
		{VoIP, 2048},
		{Audio, 2049},
		{RestrictedLowDelay, 2051},
		{RestrictedSilk, 2052},
		{RestrictedCelt, 2053},
	}
	for _, c := range checks {
		if int(c.got) != c.want {
			t.Errorf("Application(%v) = %d, want %d", c.got, int(c.got), c.want)
		}
	}
	if VoIP.String() != "voip" || Audio.String() != "audio" {
		t.Errorf("Application String() mismatch")
	}
}

func TestBandwidthValues(t *testing.T) {
	checks := []struct {
		got  Bandwidth
		want int
	}{
		{BandwidthNarrowband, 1101},
		{BandwidthMediumband, 1102},
		{BandwidthWideband, 1103},
		{BandwidthSuperWideband, 1104},
		{BandwidthFullband, 1105},
	}
	for _, c := range checks {
		if int(c.got) != c.want {
			t.Errorf("Bandwidth(%v) = %d, want %d", c.got, int(c.got), c.want)
		}
	}
}

func TestSignalValues(t *testing.T) {
	if AutoSignal != -1000 {
		t.Errorf("AutoSignal = %d, want -1000", AutoSignal)
	}
	if SignalVoice != 3001 || SignalMusic != 3002 {
		t.Errorf("Signal values mismatch")
	}
}

func TestFrameDurationValues(t *testing.T) {
	checks := []struct {
		got  FrameDuration
		want int
	}{
		{FrameSizeArg, 5000},
		{FrameSize2_5ms, 5001},
		{FrameSize5ms, 5002},
		{FrameSize10ms, 5003},
		{FrameSize20ms, 5004},
		{FrameSize40ms, 5005},
		{FrameSize60ms, 5006},
		{FrameSize80ms, 5007},
		{FrameSize100ms, 5008},
		{FrameSize120ms, 5009},
	}
	for _, c := range checks {
		if int(c.got) != c.want {
			t.Errorf("FrameDuration(%d) = %d, want %d", c.got, int(c.got), c.want)
		}
	}
}

func TestAutoConstants(t *testing.T) {
	if Auto != -1000 {
		t.Errorf("Auto = %d, want -1000", Auto)
	}
	if BitrateMax != -1 {
		t.Errorf("BitrateMax = %d, want -1", BitrateMax)
	}
}
