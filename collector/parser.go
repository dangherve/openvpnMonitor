package main

import (
	"fmt"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type client struct {
	Name, RealAddress, IPv4, IPv6 string
	Received, Sent                uint64
	ConnectedSince                int64
}

type snapshot struct {
	Timestamp int64
	Clients   map[string]client
}

var clientFields = []string{"Common Name", "Real Address", "Bytes Received", "Bytes Sent", "Connected Since"}

func parseStatus(content string, location *time.Location) (snapshot, error) {
	if !utf8.ValidString(content) {
		return snapshot{}, fmt.Errorf("invalid status encoding")
	}
	lines := strings.Split(strings.ReplaceAll(strings.TrimRight(content, "\r\n"), "\r\n", "\n"), "\n")
	if lines[len(lines)-1] != "END" {
		return snapshot{}, fmt.Errorf("incomplete status snapshot (missing END)")
	}
	switch {
	case lines[0] == "OpenVPN CLIENT LIST":
		return parseLegacy(lines, location)
	case strings.HasPrefix(lines[0], "TITLE\t"):
		return parseTagged(lines, "\t", location)
	case strings.HasPrefix(lines[0], "TITLE,"):
		return parseTagged(lines, ",", location)
	default:
		return snapshot{}, fmt.Errorf("unsupported OpenVPN status format")
	}
}

func parseTime(value string, location *time.Location) (int64, error) {
	value = strings.Join(strings.Fields(value), " ")
	for _, layout := range []string{"Mon Jan 2 15:04:05 2006", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, location); err == nil && t.Unix() > 0 {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("invalid OpenVPN timestamp")
}

func decimal(value string, maxLength int) bool {
	if len(value) == 0 || len(value) > maxLength {
		return false
	}
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}

func epoch(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if !decimal(value, 11) || err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid OpenVPN epoch")
	}
	return n, nil
}

func validHeader(header, required []string) bool {
	fields := make(map[string]bool, len(header))
	for _, field := range header {
		if field == "" || fields[field] {
			return false
		}
		fields[field] = true
	}
	for _, field := range required {
		if !fields[field] {
			return false
		}
	}
	return true
}

func rowFields(header, values []string) (map[string]string, error) {
	if len(header) != len(values) || !validHeader(header, nil) {
		return nil, fmt.Errorf("invalid OpenVPN status row")
	}
	row := make(map[string]string, len(header))
	for i, field := range header {
		row[field] = values[i]
	}
	return row, nil
}

func ipAddress(value string, ipv6 bool) (string, error) {
	if value == "" || value == "UNDEF" {
		return "", nil
	}
	ip, err := netip.ParseAddr(value)
	if err != nil || ip.Zone() != "" || ipv6 != ip.Is6() {
		return "", fmt.Errorf("invalid virtual IP address")
	}
	return value, nil
}

func byteCounter(value string) (uint64, error) {
	n, err := strconv.ParseUint(value, 10, 64)
	if !decimal(value, 20) || err != nil {
		return 0, fmt.Errorf("invalid byte counter")
	}
	return n, nil
}

func clientFromRow(row map[string]string, location *time.Location) (client, error) {
	var c client
	for _, field := range clientFields {
		if _, ok := row[field]; !ok {
			return c, fmt.Errorf("missing client field: %s", field)
		}
	}
	c.Name, c.RealAddress = row["Common Name"], row["Real Address"]
	if c.Name == "" || len(c.Name) > 255 || len(c.RealAddress) > 255 {
		return c, fmt.Errorf("invalid client identity")
	}
	var err error
	if c.IPv4, err = ipAddress(row["Virtual Address"], false); err != nil {
		return c, err
	}
	if c.IPv6, err = ipAddress(row["Virtual IPv6 Address"], true); err != nil {
		return c, err
	}
	if c.Received, err = byteCounter(row["Bytes Received"]); err != nil {
		return c, err
	}
	if c.Sent, err = byteCounter(row["Bytes Sent"]); err != nil {
		return c, err
	}
	if value, ok := row["Connected Since (time_t)"]; ok {
		c.ConnectedSince, err = epoch(value)
	} else {
		c.ConnectedSince, err = parseTime(row["Connected Since"], location)
	}
	return c, err
}

func addClient(s *snapshot, header, values []string, location *time.Location) error {
	row, err := rowFields(header, values)
	if err != nil {
		return err
	}
	c, err := clientFromRow(row, location)
	if err != nil {
		return err
	}
	if _, exists := s.Clients[c.Name]; exists {
		return fmt.Errorf("duplicate Common Name in instance; duplicate-cn is unsupported")
	}
	s.Clients[c.Name] = c
	return nil
}

func parseTagged(lines []string, delimiter string, location *time.Location) (snapshot, error) {
	s := snapshot{Clients: make(map[string]client)}
	headers := make(map[string][]string)
	global := false
	for _, line := range lines[1 : len(lines)-1] {
		values := strings.Split(line, delimiter)
		kind := values[0]
		values = values[1:]
		switch kind {
		case "TIME":
			if s.Timestamp != 0 || len(values) < 2 {
				return s, fmt.Errorf("invalid TIME row")
			}
			var err error
			if s.Timestamp, err = epoch(values[1]); err != nil {
				return s, err
			}
		case "HEADER":
			if len(values) < 2 || !validHeader(values[1:], nil) {
				return s, fmt.Errorf("invalid status header")
			}
			if _, exists := headers[values[0]]; exists {
				return s, fmt.Errorf("duplicate status header")
			}
			headers[values[0]] = values[1:]
		case "CLIENT_LIST":
			if err := addClient(&s, headers[kind], values, location); err != nil {
				return s, err
			}
		case "ROUTING_TABLE":
			if headers[kind] == nil {
				return s, fmt.Errorf("missing routing header")
			}
			if _, err := rowFields(headers[kind], values); err != nil {
				return s, err
			}
		case "GLOBAL_STATS":
			global = true
		default:
			return s, fmt.Errorf("unexpected status record: %s", kind)
		}
	}
	required := append(append([]string{}, clientFields...), "Virtual Address")
	if s.Timestamp == 0 || !global || !validHeader(headers["CLIENT_LIST"], required) ||
		headers["ROUTING_TABLE"] == nil {
		return s, fmt.Errorf("missing required status sections")
	}
	return s, nil
}

func parseLegacy(lines []string, location *time.Location) (snapshot, error) {
	s := snapshot{Clients: make(map[string]client)}
	section := "clients"
	var header []string
	for _, line := range lines[1 : len(lines)-1] {
		if line == "ROUTING TABLE" && section == "clients" && header != nil {
			section, header = "routes", nil
			continue
		}
		if line == "GLOBAL STATS" && section == "routes" && header != nil {
			section = "global"
			continue
		}
		values := strings.Split(line, ",")
		switch {
		case section == "clients" && values[0] == "Updated" && len(values) == 2 && s.Timestamp == 0:
			var err error
			if s.Timestamp, err = parseTime(values[1], location); err != nil {
				return s, err
			}
		case section == "clients" && header == nil && values[0] == "Common Name":
			if !validHeader(values, clientFields) {
				return s, fmt.Errorf("invalid legacy client header")
			}
			header = values
		case section == "routes" && header == nil && values[0] == "Virtual Address":
			if !validHeader(values, []string{"Virtual Address", "Common Name", "Real Address"}) {
				return s, fmt.Errorf("invalid legacy route header")
			}
			header = values
		case section == "clients" && header != nil:
			if err := addClient(&s, header, values, location); err != nil {
				return s, err
			}
		case section == "routes" && header != nil:
			row, err := rowFields(header, values)
			if err != nil {
				return s, err
			}
			name, value := row["Common Name"], row["Virtual Address"]
			c, exists := s.Clients[name]
			if !exists || c.RealAddress != row["Real Address"] {
				continue
			}
			// Ignore iroute subnets. Reject ambiguous host routes.
			ip, err := netip.ParseAddr(value)
			if err != nil || ip.Zone() != "" {
				continue
			}
			address := &c.IPv4
			if ip.Is6() {
				address = &c.IPv6
			}
			if *address != "" && *address != value {
				return s, fmt.Errorf("ambiguous legacy virtual address; use status-version 3")
			}
			*address = value
			s.Clients[name] = c
		case section != "global":
			return s, fmt.Errorf("unexpected legacy status record")
		}
	}
	if s.Timestamp == 0 || section != "global" {
		return s, fmt.Errorf("incomplete legacy status sections")
	}
	return s, nil
}

const maxStatusSize = 16 * 1024 * 1024

func readSnapshot(path string, location *time.Location, timeout int64) (snapshot, error) {
	// Avoid blocking on a configured FIFO or other non-regular status file.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return snapshot{}, fmt.Errorf("cannot read regular status file")
	}
	file, err := os.Open(path)
	if err != nil {
		return snapshot{}, fmt.Errorf("cannot read status file")
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || !before.Mode().IsRegular() {
		return snapshot{}, fmt.Errorf("cannot stat status file")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxStatusSize+1))
	if err != nil {
		return snapshot{}, fmt.Errorf("cannot read status file")
	}
	after, err := file.Stat()
	if err != nil || len(content) > maxStatusSize || before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) || int64(len(content)) != after.Size() {
		return snapshot{}, fmt.Errorf("status file changed during read, or exceeds size limit")
	}
	s, err := parseStatus(string(content), location)
	if err != nil {
		return s, err
	}
	return s, validateFreshness(s, time.Now().Unix(), timeout)
}

func validateFreshness(s snapshot, now, timeout int64) error {
	if s.Timestamp > now+5 || s.Timestamp < now-timeout {
		return fmt.Errorf("status snapshot is stale or clock is incorrect")
	}
	for _, c := range s.Clients {
		if c.ConnectedSince > s.Timestamp+5 {
			return fmt.Errorf("client connection time is newer than snapshot")
		}
	}
	return nil
}
