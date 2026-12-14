package sysmem

import "testing"

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		in   uint64
		want string
	}{
		{0, "0 B"},
		{512 * 1024, "512 KB"},
		{256 * 1024 * 1024, "256 MB"},
		{uint64(1.75 * float64(1<<30)), "1.75 GB"},
		{25157770936, "23.43 GB"},
	}
	for _, tc := range cases {
		if got := FormatBytes(tc.in); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAggregateTopAppsFiltersAndMerges(t *testing.T) {
	const gb = 1024 * 1024 * 1024
	raw := []RawProcess{
		{PID: 4, ExeName: "System", MemoryBytes: 10 * gb},
		{PID: 100, ExeName: "svchost.exe", MemoryBytes: 5 * gb},
		{PID: 101, ExeName: "dwm.exe", MemoryBytes: 2 * gb},
		{PID: 999, ExeName: "self.exe", MemoryBytes: 8 * gb}, // selfPID
		{PID: 201, ExeName: "chrome.exe", MemoryBytes: 2 * gb},
		{PID: 202, ExeName: "chrome.exe", MemoryBytes: 3 * gb},
		{PID: 301, ExeName: "blender.exe", MemoryBytes: 12 * gb},
		{PID: 401, ExeName: "python.exe", MemoryBytes: 1 * gb},
		{PID: 501, ExeName: "spotify.exe", MemoryBytes: 4 * gb}, // whitelisted
	}

	got := AggregateTopApps(raw, 999, []string{"Spotify"}, 3)
	if len(got) != 3 {
		t.Fatalf("expected 3 apps, got %d: %+v", len(got), got)
	}

	if got[0].Name != "Blender" || got[0].MemoryBytes != 12*gb {
		t.Fatalf("expected #1 Blender 12GB, got %+v", got[0])
	}
	if got[1].Name != "Google Chrome" || got[1].MemoryBytes != 5*gb || got[1].ProcessCount != 2 {
		t.Fatalf("expected #2 Google Chrome 5GB (2 procs), got %+v", got[1])
	}
	if got[2].Name != "Python" || got[2].MemoryBytes != 1*gb {
		t.Fatalf("expected #3 Python 1GB, got %+v", got[2])
	}
}

func TestReadMemoryStatsLive(t *testing.T) {
	stats, err := ReadMemoryStats()
	if err != nil {
		t.Fatalf("ReadMemoryStats failed: %v", err)
	}
	if stats.TotalBytes == 0 {
		t.Fatalf("expected non-zero TotalBytes")
	}
	if stats.UsedPercent < 0 || stats.UsedPercent > 100 {
		t.Fatalf("unexpected UsedPercent: %.2f", stats.UsedPercent)
	}
}

func TestListTopAppsLive(t *testing.T) {
	apps, err := ListTopApps(nil, 5)
	if err != nil {
		t.Fatalf("ListTopApps failed: %v", err)
	}
	if len(apps) == 0 {
		t.Fatalf("expected at least 1 running user app")
	}
	for i := 1; i < len(apps); i++ {
		if apps[i-1].MemoryBytes < apps[i].MemoryBytes {
			t.Fatalf("apps not sorted descending: %+v", apps)
		}
	}
}
