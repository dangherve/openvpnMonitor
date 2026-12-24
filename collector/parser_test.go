package main

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const stamp int64 = 1700000000
const connected int64 = 1699999900

func tagged(delimiter string, timestamp int64, withClient bool) string {
	when := time.Unix(timestamp, 0).UTC().Format("2006-01-02 15:04:05")
	since := time.Unix(timestamp-100, 0).UTC().Format("2006-01-02 15:04:05")
	lines := [][]string{
		{"TITLE", "OpenVPN test"},
		{"TIME", when, strconv.FormatInt(timestamp, 10)},
		{"HEADER", "CLIENT_LIST", "Common Name", "Real Address", "Virtual Address",
			"Virtual IPv6 Address", "Bytes Received", "Bytes Sent", "Connected Since",
			"Connected Since (time_t)", "Username", "Client ID", "Peer ID", "Data Channel Cipher"},
	}
	if withClient {
		lines = append(lines, []string{"CLIENT_LIST", "fixe", "[2001:db8::1]:1234", "10.8.0.2", "fd00::2",
			"123", "456", since, strconv.FormatInt(timestamp-100, 10), "UNDEF", "0", "0", "AES-256-GCM"})
	}
	lines = append(lines, []string{"HEADER", "ROUTING_TABLE", "Virtual Address", "Common Name", "Real Address", "Last Ref", "Last Ref (time_t)"})
	if withClient {
		lines = append(lines, []string{"ROUTING_TABLE", "10.8.0.2", "fixe", "[2001:db8::1]:1234", when, strconv.FormatInt(timestamp, 10)})
	}
	lines = append(lines, []string{"GLOBAL_STATS", "Max bcast/mcast queue length", "0"}, []string{"END"})
	var result []string
	for _, line := range lines {
		result = append(result, strings.Join(line, delimiter))
	}
	return strings.Join(result, "\n") + "\n"
}

func TestTagged(t *testing.T) {
	for _, v := range []struct{ name, delimiter string }{{"v2", ","}, {"v3", "\t"}} {
		t.Run(v.name, func(t *testing.T) {
			input := tagged(v.delimiter, stamp, true)
			s, err := parseStatus(input, time.UTC)
			if err != nil || s.Timestamp != stamp || len(s.Clients) != 1 {
				t.Fatalf("snapshot: %+v, %v", s, err)
			}
			c := s.Clients["fixe"]
			if c.Name != "fixe" || c.IPv4 != "10.8.0.2" || c.IPv6 != "fd00::2" ||
				c.RealAddress != "[2001:db8::1]:1234" || c.ConnectedSince != connected || c.Received != 123 || c.Sent != 456 {
				t.Fatalf("unexpected client: %+v", c)
			}
			empty, err := parseStatus(tagged(v.delimiter, stamp, false), time.UTC)
			if err != nil || len(empty.Clients) != 0 {
				t.Fatalf("empty: %+v, %v", empty, err)
			}
			line := strings.Split(input, "\n")[3]
			reject := map[string]string{
				"incomplete": strings.TrimSuffix(input, "END\n"),
				"duplicate":  strings.Replace(input, line, line+"\n"+line, 1),
				"bad IP":     strings.Replace(input, "10.8.0.2", "not-an-ip", 1),
				"bad bytes":  strings.Replace(input, v.delimiter+"123"+v.delimiter, v.delimiter+"-1"+v.delimiter, 1),
				"no global":  strings.Replace(input, "GLOBAL_STATS", "OTHER", 1),
			}
			for name, broken := range reject {
				if _, err := parseStatus(broken, time.UTC); err == nil {
					t.Errorf("accepted %s", name)
				}
			}
			if _, err := parseStatus(strings.ReplaceAll(input, "\n", "\r\n"), time.UTC); err != nil {
				t.Errorf("CRLF: %v", err)
			}
		})
	}
}

func TestLegacy(t *testing.T) {
	const legacy = `OpenVPN CLIENT LIST
Updated,2023-11-14 22:13:20
Common Name,Real Address,Bytes Received,Bytes Sent,Connected Since
fixe,192.0.2.1:1234,123,456,2023-11-14 22:11:40
ROUTING TABLE
Virtual Address,Common Name,Real Address,Last Ref
10.8.0.2,fixe,192.0.2.1:1234,2023-11-14 22:13:20
fd00::2,fixe,192.0.2.1:1234,2023-11-14 22:13:20
10.9.0.0/24,fixe,192.0.2.1:1234,2023-11-14 22:13:20
GLOBAL STATS
Max bcast/mcast queue length,0
END
`
	s, err := parseStatus(legacy, time.UTC)
	c := s.Clients["fixe"]
	if err != nil || s.Timestamp != stamp || c.IPv4 != "10.8.0.2" || c.IPv6 != "fd00::2" || c.ConnectedSince != connected {
		t.Fatalf("legacy: %+v %v", s, err)
	}
	ambiguous := strings.Replace(legacy, "GLOBAL STATS\n", "10.8.0.3,fixe,192.0.2.1:1234,2023-11-14 22:13:20\nGLOBAL STATS\n", 1)
	for _, broken := range []string{ambiguous, strings.TrimSuffix(legacy, "END\n")} {
		if _, err := parseStatus(broken, time.UTC); err == nil {
			t.Fatal("accepted broken legacy input")
		}
	}
	for input, expected := range map[string]int64{
		"Tue Nov 14 22:13:20 2023": stamp,
		"Thu Jan  4 12:00:00 2024": 1704369600,
	} {
		actual, err := parseTime(input, time.UTC)
		if err != nil || actual != expected {
			t.Errorf("%q: %d, %v", input, actual, err)
		}
	}
	zone := time.FixedZone("test", 3600)
	if actual, err := parseTime("2023-11-14 23:13:20", zone); err != nil || actual != stamp {
		t.Errorf("timezone: %d, %v", actual, err)
	}
}

func TestCountersAndFreshness(t *testing.T) {
	max, err := byteCounter("18446744073709551615")
	if err != nil || max != math.MaxUint64 {
		t.Fatalf("max counter: %d %v", max, err)
	}
	for _, input := range []string{"", "-1", "+1", "18446744073709551616", "x"} {
		if _, err := byteCounter(input); err == nil {
			t.Errorf("accepted counter %q", input)
		}
	}
	for _, tc := range []struct {
		timestamp, since int64
		valid            bool
	}{
		{stamp, stamp - 100, true},
		{stamp - 60, stamp - 100, true},
		{stamp - 61, stamp - 100, false},
		{stamp + 6, stamp, false},
		{stamp, stamp + 6, false},
	} {
		s := snapshot{Timestamp: tc.timestamp, Clients: map[string]client{"test": {ConnectedSince: tc.since}}}
		if err := validateFreshness(s, stamp, 60); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestReadSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status")
	now := time.Now().Unix()
	if err := os.WriteFile(path, []byte(tagged("\t", now, true)), 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := readSnapshot(path, time.UTC, 60); err != nil || s.Timestamp != now {
		t.Fatalf("%+v %v", s, err)
	}
	if err := os.WriteFile(path, []byte(tagged("\t", now-120, true)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSnapshot(path, time.UTC, 60); err == nil {
		t.Fatal("accepted stale status")
	}
	if _, err := readSnapshot(path+"missing", time.UTC, 60); err == nil {
		t.Fatal("accepted missing status")
	}
}
