package host

// The links of a world, and the carriers that each speaks for.
//
// A schedule message, an availability message and a reply to a request
// are the words of a carrier. A jetway gateway takes them from a link
// that speaks for that carrier, and refuses them from another link
// (jetway pkg/gateway/speaks.go). With no word from the world, a link
// speaks for the carrier of its own peer. A world has links of 2 kinds,
// and this file says which is which.
//
// A relay carries the words of each carrier, because each carrier is
// behind it: the link to the switch at a carrier's system and at a
// distribution system, a trunk between 2 switches of the world, and the
// link to the switch in the start pack of a carrier that runs on a node
// of its holder. The switch is the node that knows which link a message
// came on, and it holds each party to its own carriers before it passes
// a message on. A system behind the switch cannot tell, and does not
// try.
//
// A party's own link speaks for its own carriers. The link of a carrier
// at the switch speaks for that carrier, which is the gateway's rule
// with no word from the world. The link of a distribution system at the
// switch speaks for no carrier: a system asks for seats, cancels and
// reports what it holds, and those are its own words. The trunk of a
// joined world speaks for the carriers that the world named in its
// hello, and for no carrier of this world.

// RelayLink is the carriers that a relay speaks for: each carrier.
func RelayLink() []string { return []string{"*"} }

// OwnLink is the carriers that the link of 1 party speaks for: the
// carriers that are that party's own. A list of none is the rule of the
// gateway: the carrier of the link's own peer.
func OwnLink(carriers ...string) []string {
	out := make([]string, 0, len(carriers))
	for _, c := range carriers {
		if c != "" && c != "*" {
			out = append(out, c)
		}
	}
	return out
}
