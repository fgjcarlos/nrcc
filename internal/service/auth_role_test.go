package service

import (
	"testing"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
)

// #1124: the role seen by VerifyToken comes from the stored user, so a role
// change takes effect on tokens issued before it.
func TestVerifyToken_RoleFollowsStoredUser(t *testing.T) {
	svc := newTestAuthService(t)
	// A second admin keeps the last-admin guard out of the way.
	if err := svc.CreateUser(&model.CCUser{ID: "root", Username: "root", Role: model.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	user := &model.CCUser{ID: "r1", Username: "r1", Role: model.RoleAdmin}
	if err := svc.CreateUser(user); err != nil {
		t.Fatal(err)
	}
	token, err := svc.GenerateToken(user)
	if err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		name string
		to   model.UserRole
	}{{"demotion", model.RoleViewer}, {"promotion", model.RoleAdmin}}
	for _, step := range steps {
		if _, err := svc.UpdateUserRole("r1", step.to, time.Now().Format(time.RFC3339)); err != nil {
			t.Fatalf("%s: UpdateUserRole: %v", step.name, err)
		}
		claims, err := svc.VerifyToken(token)
		if err != nil {
			t.Fatalf("%s: VerifyToken: %v", step.name, err)
		}
		if claims.Role != step.to {
			t.Fatalf("%s: role = %q, want %q", step.name, claims.Role, step.to)
		}
	}
}
