package airline

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Seats by role.
//
// A carrier's seat has 1 holder, who takes it. The holder can give a
// department, or several, to another holder: a person or a model, with a
// token of its own. That is a role. Each department then has 1 holder:
// the role that it was given to, or else the seat's holder. A holder acts
// only in its departments: it sets them to manual, answers their
// decisions and uses their levers. Each holder reads everything of the
// carrier, as anyone does. The seat's holder takes a department back, and
// a role's holder gives its role back. A seat with no role is as a seat
// was before there were roles.

// Role is a part of a carrier's seat that its holder gave to another
// holder.
type Role struct {
	// ID names the role within its seat. It is not a secret.
	ID     string `json:"id"`
	Holder string `json:"holder"`
	// Kind and Model are as a seat's: what the seat's holder said of the
	// role's holder. The world does not check them.
	Kind  string `json:"kind"`
	Model string `json:"model,omitempty"`
	// Departments is the departments that the role holds, by key.
	Departments []string  `json:"departments"`
	Since       time.Time `json:"since"`
	// Answered and Defaulted count the decisions of the role's
	// departments. They are in the seat's counts too.
	Answered  int `json:"answered"`
	Defaulted int `json:"defaulted"`
	token     string
}

// has reports whether the role holds a department.
func (r *Role) has(dept string) bool {
	for _, d := range r.Departments {
		if d == dept {
			return true
		}
	}
	return false
}

// RoleState is a role as persisted, with its token.
type RoleState struct {
	ID          string    `json:"id"`
	Holder      string    `json:"holder"`
	Kind        string    `json:"kind,omitempty"`
	Model       string    `json:"model,omitempty"`
	Departments []string  `json:"departments"`
	Token       string    `json:"token"`
	Since       time.Time `json:"since"`
	Answered    int       `json:"answered,omitempty"`
	Defaulted   int       `json:"defaulted,omitempty"`
}

// SeatRole is the name of the seat's own holder where a role's id goes.
const SeatRole = "seat"

// Autopilot is the kind of a change that no holder made.
const Autopilot = "autopilot"

// Who is the holder that a token belongs to.
type Who struct {
	Holder string `json:"holder"`
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	// Role is SeatRole for the seat's holder, and the role's id for the
	// holder of a role.
	Role string `json:"role"`
}

// ErrOtherRole is a token that holds a part of the seat, and not the part
// that the request is for.
var ErrOtherRole = errors.New("airline: another holder has this department")

// Refused reports whether an error is a refusal of the token: it holds
// nothing of the seat, or not the part that was asked for.
func Refused(err error) bool {
	return errors.Is(err, ErrNotHeld) || errors.Is(err, ErrOtherRole)
}

// roleOf is the role that holds a department, or nil for the seat's
// holder.
func (s *Seat) roleOf(dept string) *Role {
	for i := range s.Roles {
		if s.Roles[i].has(dept) {
			return &s.Roles[i]
		}
	}
	return nil
}

// whoHolds is the holder of a department of the seat.
func (s *Seat) whoHolds(dept string) Who {
	if r := s.roleOf(dept); r != nil {
		return Who{Holder: r.Holder, Kind: r.Kind, Model: r.Model, Role: r.ID}
	}
	return Who{Holder: s.Holder, Kind: s.Kind, Model: s.Model, Role: SeatRole}
}

// identify is the holder that a token belongs to. role is nil for the
// seat's own holder. Each token of the seat is compared, so the time does
// not say which one matched.
func (s *Seat) identify(token string) (who Who, role *Role, ok bool) {
	if tokenMatch(s.token, token) {
		who, ok = Who{Holder: s.Holder, Kind: s.Kind, Model: s.Model, Role: SeatRole}, true
	}
	for i := range s.Roles {
		if r := &s.Roles[i]; tokenMatch(r.token, token) {
			who, role, ok = Who{Holder: r.Holder, Kind: r.Kind, Model: r.Model, Role: r.ID}, r, true
		}
	}
	return who, role, ok
}

// may is the holder that a token belongs to, when that holder has the
// department. ErrNotHeld is a token of no holder, and ErrOtherRole a
// holder of another part of the seat.
func (s *Seat) may(token, dept string) (Who, error) {
	who, role, ok := s.identify(token)
	if !ok {
		return Who{}, ErrNotHeld
	}
	has := s.roleOf(dept)
	if has == role {
		return who, nil
	}
	return who, fmt.Errorf("%w: %s holds %s, and %s holds %s", ErrOtherRole, s.whoHolds(dept).Holder, dept, who.Holder, strings.Join(s.departmentsOf(role), ", "))
}

// departmentsOf is the departments of a role, or of the seat's holder for
// nil: every department that no role has. They are in the order of
// Departments.
func (s *Seat) departmentsOf(role *Role) []string {
	out := []string{}
	for _, d := range Departments {
		if s.roleOf(d.Key) == role {
			out = append(out, d.Key)
		}
	}
	return out
}

// public is the seat as others may see it: a copy that shares nothing
// with the seat, with who holds each department that was given away.
func (s *Seat) public() Seat {
	out := *s
	out.token = ""
	out.Manual = make(map[string]bool, len(s.Manual))
	for k, v := range s.Manual {
		out.Manual[k] = v
	}
	out.AskFrom = copyInts(s.AskFrom)
	out.Roles, out.Holds = nil, nil
	for _, r := range s.Roles {
		r.token = ""
		r.Departments = append([]string(nil), r.Departments...)
		out.Roles = append(out.Roles, r)
		for _, d := range r.Departments {
			if out.Holds == nil {
				out.Holds = map[string]string{}
			}
			out.Holds[d] = r.Holder
		}
	}
	return out
}

// newToken is a token of 96 bits.
func newToken() string {
	b := make([]byte, 12)
	rand.Read(b) //nolint:errcheck
	return hex.EncodeToString(b)
}

// Give gives departments of a carrier's seat to another holder, as a new
// role. Only the seat's holder gives. The role's token comes back once:
// whoever has it acts in those departments. A department that a role
// already has must be taken back first.
func (r *Registry) Give(carrier, token, holder, kind, model string, depts []string) (Role, string, error) {
	carrier = strings.ToUpper(strings.TrimSpace(carrier))
	holder = strings.TrimSpace(holder)
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok {
		return Role{}, "", ErrNotHeld
	}
	by, role, ok := s.identify(token)
	if !ok {
		return Role{}, "", ErrNotHeld
	}
	if role != nil {
		return Role{}, "", fmt.Errorf("%w: only %s, who holds the seat, gives a department", ErrOtherRole, s.Holder)
	}
	if holder == "" {
		return Role{}, "", fmt.Errorf("airline: a role needs a holder")
	}
	if len(holder) > 80 {
		holder = holder[:80]
	}
	var keys []string
	seen := map[string]bool{}
	for _, d := range depts {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || seen[d] {
			continue
		}
		if !departmentKnown(d) {
			return Role{}, "", fmt.Errorf("airline: no department %q", d)
		}
		if has := s.roleOf(d); has != nil {
			return Role{}, "", fmt.Errorf("airline: %s holds %s: take it back first", has.Holder, d)
		}
		seen[d] = true
		keys = append(keys, d)
	}
	if len(keys) == 0 {
		return Role{}, "", fmt.Errorf("airline: a role needs a department")
	}
	kind = seatKind(kind)
	if kind != Model {
		model = ""
	}
	if model = strings.TrimSpace(model); len(model) > 80 {
		model = model[:80]
	}
	s.roleSeq++
	nr := Role{ID: fmt.Sprintf("r%d", s.roleSeq), Holder: holder, Kind: kind, Model: model, Departments: keys, Since: r.Now(), token: newToken()}
	s.Roles = append(s.Roles, nr)
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: fmt.Sprintf("%s gave %s to %s%s, as role %s", by.Holder, strings.Join(keys, ", "), holder, kindWords(kind, model), nr.ID)})
	r.auditRole(carrier, by, "give", nr.ID, holder, kind, keys, "", strings.Join(keys, ", "))
	r.changed()
	out := nr
	out.token = ""
	out.Departments = append([]string(nil), keys...)
	return out, nr.token, nil
}

// kindWords says that a holder is a model, and which, as a tape line has
// it. It is empty for a person.
func kindWords(kind, model string) string {
	if kind != Model {
		return ""
	}
	if model != "" {
		return ", a model (" + model + ")"
	}
	return ", a model"
}

// TakeBack takes departments back from a role, for the seat's holder.
// With no department it takes each one. A role that has no department
// left has ended, and its token holds nothing.
func (r *Registry) TakeBack(carrier, token, id string, depts []string) error {
	carrier = strings.ToUpper(strings.TrimSpace(carrier))
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok {
		return ErrNotHeld
	}
	by, role, ok := s.identify(token)
	if !ok {
		return ErrNotHeld
	}
	if role != nil {
		return fmt.Errorf("%w: only %s, who holds the seat, takes a department back", ErrOtherRole, s.Holder)
	}
	at := -1
	for i := range s.Roles {
		if s.Roles[i].ID == strings.TrimSpace(id) {
			at = i
		}
	}
	if at < 0 {
		return fmt.Errorf("airline: %s has no role %q", carrier, id)
	}
	target := &s.Roles[at]
	had := strings.Join(target.Departments, ", ")
	back := map[string]bool{}
	for _, d := range depts {
		if d = strings.ToLower(strings.TrimSpace(d)); d == "" {
			continue
		}
		if !target.has(d) {
			return fmt.Errorf("airline: role %s of %s does not hold %s: it holds %s", target.ID, target.Holder, d, had)
		}
		back[d] = true
	}
	var keep, gone []string
	for _, d := range target.Departments {
		if len(back) == 0 || back[d] {
			gone = append(gone, d)
		} else {
			keep = append(keep, d)
		}
	}
	holder, kind, rid := target.Holder, target.Kind, target.ID
	text := fmt.Sprintf("%s took %s back from %s", by.Holder, strings.Join(gone, ", "), holder)
	if len(keep) == 0 {
		s.Roles = append(s.Roles[:at], s.Roles[at+1:]...)
		text += ": role " + rid + " has ended"
	} else {
		target.Departments = keep
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: text})
	r.auditRole(carrier, by, "take back", rid, holder, kind, gone, had, strings.Join(keep, ", "))
	r.changed()
	return nil
}

// LeaveRole gives a role back, for the role's own holder: its departments
// go back to the seat's holder. left is false, with no error, for a token
// that is not a role's.
func (r *Registry) LeaveRole(carrier, token string) (left bool, err error) {
	carrier = strings.ToUpper(strings.TrimSpace(carrier))
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[carrier]
	if !ok {
		return false, nil
	}
	who, role, ok := s.identify(token)
	if !ok || role == nil {
		return false, nil
	}
	gone := append([]string(nil), role.Departments...)
	rid := role.ID
	for i := range s.Roles {
		if s.Roles[i].ID == rid {
			s.Roles = append(s.Roles[:i], s.Roles[i+1:]...)
			break
		}
	}
	r.emit(Event{At: r.Now(), Carrier: carrier, Kind: "seat", Text: fmt.Sprintf("%s gave %s back to %s: role %s has ended", who.Holder, strings.Join(gone, ", "), s.Holder, rid)})
	r.auditRole(carrier, who, "give back", rid, who.Holder, who.Kind, gone, strings.Join(gone, ", "), "")
	r.changed()
	return true, nil
}

// Holder is the holder that a token belongs to, and the departments that
// it holds. ok is false for a token of no holder of the carrier.
func (r *Registry) Holder(carrier, token string) (who Who, depts []string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, held := r.seats[strings.ToUpper(carrier)]
	if !held {
		return Who{}, nil, false
	}
	who, role, ok := s.identify(token)
	if !ok {
		return Who{}, nil, false
	}
	return who, s.departmentsOf(role), true
}

// May says whether a token's holder has a department of a carrier, and
// who the holder is. The error is ErrNotHeld for a token of no holder,
// and wraps ErrOtherRole for a holder of another part of the seat.
func (r *Registry) May(carrier, token, dept string) (Who, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.seats[strings.ToUpper(carrier)]
	if !ok {
		return Who{}, ErrNotHeld
	}
	return s.may(token, dept)
}

// InboxOf is the open decisions of the departments that a token's holder
// has, oldest first. A token of no holder gets every open decision, as
// Inbox gives them.
func (r *Registry) InboxOf(carrier, token string) []Decision {
	carrier = strings.ToUpper(carrier)
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.seats[carrier]
	var role *Role
	mine := false
	if s != nil {
		_, role, mine = s.identify(token)
	}
	out := []Decision{}
	for _, d := range r.inbox[carrier] {
		if mine && s.roleOf(d.Department) != role {
			continue
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// auditRole records a role that was given, taken back or given back:
// before and after are the departments that the role held and holds.
func (r *Registry) auditRole(carrier string, by Who, what, id, holder, kind string, depts []string, before, after string) {
	r.audit(carrier, by, "", ActRole, what, map[string]any{"role": id, "holder": holder, "kind": kind, "departments": depts}, before, after, "", "")
}

// auditRefusal records that the world refused a holder in a department
// that another holder has. A token of no holder leaves no record: the
// world does not know whose it is.
func (r *Registry) auditRefusal(carrier string, who Who, dept, act, what string, err error) {
	if errors.Is(err, ErrOtherRole) {
		r.audit(carrier, who, dept, act, what, nil, "", "", "", err.Error())
	}
}

// DepartmentOfAction is the department that a lever belongs to.
func DepartmentOfAction(kind string) (string, bool) {
	for _, a := range Actions {
		if a.Kind == kind {
			return a.Department, true
		}
	}
	return "", false
}
