package docker

import (
	"slices"
	"testing"
)

func TestProjectTargets(t *testing.T) {
	items := []Workload{
		{ContainerInfo: ContainerInfo{ID: "db", State: "running"}, Project: "my", Service: "db"},
		{ContainerInfo: ContainerInfo{ID: "api", State: "exited"}, Project: "my", Service: "api"},
		{ContainerInfo: ContainerInfo{ID: "job", State: "running"}, Project: "my", Service: "api", OneOff: true},
		{ContainerInfo: ContainerInfo{ID: "other", State: "running"}, Project: "other", Service: "db"},
	}
	for action, want := range map[string][]string{"start": {"api"}, "stop": {"db"}, "restart": {"api", "db"}, "rm": nil} {
		if got := ProjectTargets(items, "my", action); !slices.Equal(got, want) {
			t.Fatalf("%s got %v", action, got)
		}
	}
}
