// Package inspect parses the mesh inspect command and formats database summaries
// and diagnostics.
package inspect

type InspectAction int64

const (
	InspectActionSummary = 0
	InspectActionUsers   = 1
	InspectActionUser    = 2
	InspectActionDoctor  = 3
	InspectActionUnknown = 4
)

type InspectCommand struct {
	Action InspectAction
	User   string
	Name   string
	Usage  string
}

func Parse(arguments []string) InspectCommand {
	if len(arguments) == 0 {
		return InspectCommand{Action: InspectActionSummary}
	}
	name := arguments[0]
	if name == "summary" {
		return InspectCommand{Action: InspectActionSummary}
	}
	if name == "users" {
		return InspectCommand{Action: InspectActionUsers}
	}
	if name == "user" {
		if len(arguments) != 2 {
			return InspectCommand{Action: InspectActionUser, Usage: "usage: mesh inspect user <user_id_hash>"}
		}
		return InspectCommand{Action: InspectActionUser, User: arguments[1]}
	}
	if name == "doctor" {
		if len(arguments) != 2 {
			return InspectCommand{Action: InspectActionDoctor, Usage: "usage: mesh inspect doctor <user_id_hash>"}
		}
		return InspectCommand{Action: InspectActionDoctor, User: arguments[1]}
	}
	return InspectCommand{Action: InspectActionUnknown, Name: name}
}
