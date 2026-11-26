package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func profileOf(t *testing.T, root string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, testBase+"/.shared/profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFilesModuleUsesSourcesFile(t *testing.T) {
	_, root := installUnderRoot(t, "files")
	s := profileOf(t, root)
	if !strings.Contains(s, "files-from:") || !strings.Contains(s, testBase+"/files/sources.txt") {
		t.Errorf("profile:\n%s", s)
	}
	src, err := os.ReadFile(filepath.Join(root, testBase+"/files/sources.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(src), "\n") {
		if l == "/etc" || l == "/opt" {
			t.Errorf("example source overlaps docker-host: %s", l)
		}
	}
}

func TestDockerHostWiresStopAndStartHooks(t *testing.T) {
	_, root := installUnderRoot(t, "docker-host")
	s := profileOf(t, root)
	scripts := testBase + "/docker-host/scripts/"
	ord := func(items ...string) {
		last := -1
		for _, it := range items {
			i := strings.Index(s, scripts+it)
			if i < 0 || i < last {
				t.Fatalf("%s missing or out of order in:\n%s", it, s)
			}
			last = i
		}
	}
	ord("docker-stop-containers.sh", "dump-databases.sh") // run-before
	ord("cleanup.sh", "docker-start-containers.sh")      // run-finally
	if !strings.Contains(s, "exclude:") || !strings.Contains(s, "- "+testBase+"/.shared/repository") {
		t.Errorf("repository not excluded:\n%s", s)
	}
}
