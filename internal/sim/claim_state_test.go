package sim

import "testing"

// The token of a claim is in the state file, so the holder's node has
// its link after the world starts again. A claim of a file that has no
// token gets a new one, and never the token of the world's own system.
func TestAClaimsTokenIsKeptInTheState(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "claim"})
	code := s.Manifest.Carriers[0].Designator
	pack, err := s.Claim(code)
	if err != nil {
		t.Fatal(err)
	}
	st := s.snapshot()
	if st.Claims[code] != pack.Token || len(st.Claims) != 1 {
		t.Fatalf("the state has the claims %v; want the token of %s", st.Claims, code)
	}
	if err := s.Unclaim(code); err != nil {
		t.Fatal(err)
	}
	if st := s.snapshot(); len(st.Claims) != 0 {
		t.Fatalf("the state keeps the token of a claim that is over: %v", st.Claims)
	}
	// The world starts again from the file of a claim.
	s.restoreClaims([]string{code}, st.Claims)
	if got, _ := s.Pack(code); got == nil || got.Token != pack.Token {
		t.Fatalf("the claim that the state kept has another token: %+v", got)
	}
	if err := s.Unclaim(code); err != nil {
		t.Fatal(err)
	}
	// A file of a version before this one names the carrier and no token.
	s.restoreClaims([]string{code}, nil)
	got, _ := s.Pack(code)
	if got == nil || len(got.Token) != 32 || got.Token == pack.Token || got.Token == linkToken("claim", code) {
		t.Fatalf("a claim with no token in the file: %+v", got)
	}
}
