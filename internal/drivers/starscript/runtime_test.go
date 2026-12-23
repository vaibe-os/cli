package starscript

import (
	"context"
	"testing"
)

func TestScriptLimits(t *testing.T) {
	for _, src := range []string{"load(\"os\",\"system\")", "def main(c,a):\n    return host(\"read\",\"/etc/passwd\")", "def main(c,a):\n    for i in range(50000000):\n        pass", "def main(c,a):\n    return getenv(\"TOKEN\")"} {
		if _, e := Execute(t.Context(), []byte(src), "test", nil, nil); e == nil {
			t.Fatalf("allowed %s", src)
		}
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := Execute(c, []byte("def main(c,a):\n    return True"), "test", nil, nil); e == nil {
		t.Fatal("ignored cancellation")
	}
}
