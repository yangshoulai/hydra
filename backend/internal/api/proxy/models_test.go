package proxy

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/yangshoulai/hydra/internal/models"
)

func TestFilterModelsByTokenScope(t *testing.T) {
	list := []models.Model{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	ctxWith := func(value any, set bool) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if set {
			c.Set("access_token_allowed_models", value)
		}
		return c
	}
	cases := []struct {
		name  string
		value any
		set   bool
		want  int
	}{
		{"unrestricted", []string{}, true, 3},
		{"whitelist", []string{"b", "x"}, true, 1},
		{"missing permission fails closed", nil, false, 0},
		{"malformed permission fails closed", "a,b", true, 0},
	}
	for _, tc := range cases {
		if got := filterModelsByTokenScope(ctxWith(tc.value, tc.set), list); len(got) != tc.want {
			t.Errorf("%s: got %d models, want %d", tc.name, len(got), tc.want)
		}
	}
}
