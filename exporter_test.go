package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

func newServer(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

const (
	cloudJSON = `[{"nbrOfFailedRequests":0,"state":"OK","service":"Alarmierung"}]`
	mqttJSON  = `{"defaultBroker":"OK","kubernetes":"NOT_USED"}`
)

// FE2 on Windows reports freeMemory and nbrOfLoggedErrors.
func TestCollectWindows(t *testing.T) {
	srv := newServer(t, map[string]string{
		"/rest/monitoring/input":    `[{"name":"Fax","id":"a1","state":"OK"},{"name":"Temp","id":"b2","state":"ERROR"}]`,
		"/rest/monitoring/input/a1": `{"name":"Fax","state":"OK","message":null}`,
		// b2 detail is missing (404): the input must still be reported
		"/rest/monitoring/cloud":  cloudJSON,
		"/rest/monitoring/status": `{"state":"WARN","message":"","nbrOfLoggedErrors":3,"redundancyState":{"state":"OK","current":"STANDALONE","configured":"STANDALONE"}}`,
		"/rest/monitoring/mqtt":   mqttJSON,
		"/rest/monitoring/system": `{"freeMemory":2,"disks":[{"disk":"C:\\","freeSpace":1}]}`,
	})

	expected := `
# HELP fe2_alarm_input_state Current state of an alarm input
# TYPE fe2_alarm_input_state gauge
fe2_alarm_input_state{id="a1",name="Fax",state="ERROR"} 0
fe2_alarm_input_state{id="a1",name="Fax",state="NOT_USED"} 0
fe2_alarm_input_state{id="a1",name="Fax",state="OK"} 1
fe2_alarm_input_state{id="b2",name="Temp",state="ERROR"} 1
fe2_alarm_input_state{id="b2",name="Temp",state="NOT_USED"} 0
fe2_alarm_input_state{id="b2",name="Temp",state="OK"} 0
# HELP fe2_free_disk_space Free space on storage disks in bytes
# TYPE fe2_free_disk_space gauge
fe2_free_disk_space{drive_letter="C"} 1.073741824e+09
# HELP fe2_free_memory Free Java heap of the FE2 server in bytes (not host RAM)
# TYPE fe2_free_memory gauge
fe2_free_memory 2.097152e+06
# HELP fe2_logged_errors Number of errors in the last 60 minutes
# TYPE fe2_logged_errors gauge
fe2_logged_errors 3
# HELP fe2_up Was the last scrape successful
# TYPE fe2_up gauge
fe2_up 1
`
	err := testutil.CollectAndCompare(NewExporter(srv.URL, "key"), strings.NewReader(expected),
		"fe2_alarm_input_state", "fe2_free_disk_space", "fe2_free_memory", "fe2_logged_errors", "fe2_up")
	if err != nil {
		t.Fatal(err)
	}
}

// FE2 on Linux/Docker omits freeMemory and nbrOfLoggedErrors: they must not
// be reported as 0.
func TestCollectLinuxOmitsMissingFields(t *testing.T) {
	srv := newServer(t, map[string]string{
		"/rest/monitoring/input":  `[]`,
		"/rest/monitoring/cloud":  cloudJSON,
		"/rest/monitoring/status": `{"state":"OK","message":"","redundancyState":{"state":"OK","current":"MASTER","configured":"MASTER"}}`,
		"/rest/monitoring/mqtt":   mqttJSON,
		"/rest/monitoring/system": `{"smallestFreeDiskSpaceInGb":465,"smallestDiskName":"/","disks":[{"disk":"/","freeSpace":465}]}`,
	})

	e := NewExporter(srv.URL, "key")
	if n := testutil.CollectAndCount(e, "fe2_free_memory", "fe2_logged_errors"); n != 0 {
		t.Fatalf("expected no free_memory/logged_errors series, got %d", n)
	}
	up := "# HELP fe2_up Was the last scrape successful\n# TYPE fe2_up gauge\nfe2_up 1\n"
	if err := testutil.CollectAndCompare(e, strings.NewReader(up), "fe2_up"); err != nil {
		t.Fatal(err)
	}
}

func TestGetValue(t *testing.T) {
	v, err := InputDetail{Message: "Temperatur: 21,5 °C"}.GetValue()
	if err != nil || v != 21.5 {
		t.Fatalf("got %v, %v", v, err)
	}
	if _, err := (InputDetail{}).GetValue(); err == nil {
		t.Fatal("expected error for null message")
	}
}
