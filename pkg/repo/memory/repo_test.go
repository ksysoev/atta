package memory

import (
	"testing"

	"github.com/ksysoev/atta/pkg/repo/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Store {
		t.Helper()

		return New()
	})
}
