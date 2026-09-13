package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"reasonix/internal/config"
	"reasonix/internal/control"
	"reasonix/internal/tool"
)

func TestScheduleRoutesListAndStopTimers(t *testing.T) {
	ctrl := control.New(control.Options{BuiltinTimerEnabled: true, SessionPath: filepath.Join(t.TempDir(), "session.jsonl")})
	defer ctrl.Close()
	after := int64(60)
	created, err := ctrl.CreateSchedule(tool.ScheduleCreateRequest{Prompt: "stand up", AfterSeconds: &after})
	if err != nil {
		t.Fatal(err)
	}
	handler := New(ctrl, NewBroadcaster(), config.ServeConfig{}).Handler()

	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/schedules", nil))
	if list.Code != http.StatusOK {
		t.Fatalf("GET /schedules = %d: %s", list.Code, list.Body)
	}
	var snapshot tool.ScheduleSnapshot
	if err := json.NewDecoder(list.Body).Decode(&snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Items) != 1 || snapshot.Items[0].ID != created.ID {
		t.Fatalf("snapshot = %+v", snapshot)
	}

	stop := httptest.NewRecorder()
	handler.ServeHTTP(stop, httptest.NewRequest(http.MethodDelete, "/schedules/"+created.ID, nil))
	if stop.Code != http.StatusOK {
		t.Fatalf("DELETE timer = %d: %s", stop.Code, stop.Body)
	}
	if got := ctrl.ScheduleSnapshot(); len(got.Items) != 0 {
		t.Fatalf("timers after delete = %+v", got.Items)
	}
}
