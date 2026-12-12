// Island evidence rules ported from git.waozi.xyz/waozi/shovey at 21e2305b2a63.
package main

type ShoveyGame struct {
	Tiles       [240]int32
	Decorations [240]int32
	Ground      [240]int32
	Objects     [240]int32
	LightFrom   [240]int32
	Level       int32
	Player      int32
	Direction   int32
	Powers      int32
	Keys        int32
	Moves       int32
	Teleports   int32
	FinaleLevel int32
	Won         bool
	Lost        bool
}

type ShoveyTally struct {
	Balls  int32
	Apples int32
	Closed int32
}

const SHOVEY_WIDTH = 12
const SHOVEY_HEIGHT = 20
const SHOVEY_CELLS = 240
const SHOVEY_TRAIL = 1
const SHOVEY_REVERSE = 2
const SHOVEY_CHARGED = 4
const SHOVEY_AMMO = 8
const SHOVEY_SLIDE = 16
const SHOVEY_CRACKED_WALL = 62
const SHOVEY_PIT = 65
const SHOVEY_ICE = 70
const SHOVEY_CRACKED_FLOOR = 71
const SHOVEY_BOMB = 72
const SHOVEY_DUCK = 82
const SHOVEY_CHICKEN = 82
const SHOVEY_DOG = 82
const SHOVEY_TURTLE = 83
const SHOVEY_TREE = 84
const SHOVEY_CRAB = 88
const SHOVEY_FISH = 89
const SHOVEY_GATE = 92
const SHOVEY_LEVER = 93
const SHOVEY_LEVER_ON = 94
const SHOVEY_DOOR = 104
const SHOVEY_DOOR_OPEN = 105
const SHOVEY_LANTERN = 106
const SHOVEY_BOULDER = 122
const SHOVEY_OPEN_GATE = 123
const SHOVEY_MOSS_WALL = 127
const SHOVEY_MOSS_BUTTON = 131
const SHOVEY_LAST_BUTTON = 134
const SHOVEY_BLUE_GOAL = 143
const SHOVEY_GREEN_GOAL = 147
const SHOVEY_BOAT = 148
const SHOVEY_FLOATING_CRATE = 149
const SHOVEY_MIRROR_NE = 150
const SHOVEY_MIRROR_NW = 151
const SHOVEY_LASER_LEFT = 152
const SHOVEY_LASER_UP = 153
const SHOVEY_LASER_RIGHT = 154
const SHOVEY_LASER_DOWN = 155
const SHOVEY_LASER_RECEIVER = 156
const SHOVEY_BEES = 167
const SHOVEY_HIVE = 168
const SHOVEY_SHOOTER_LEFT = 169
const SHOVEY_SHOOTER_UP = 170
const SHOVEY_SHOOTER_RIGHT = 171
const SHOVEY_SHOOTER_DOWN = 172
const SHOVEY_LAST_KIND = 172
const SHOVEY_SHOOTER_INTERVAL = 3
const SHOVEY_MUSHROOMS = 135
const SHOVEY_LILY_PADS = 138
const SHOVEY_BUSH = 139
const SHOVEY_BARREL = 141
const SHOVEY_STUMP = 142
const SHOVEY_PINE = 158
const SHOVEY_MOSSY_BOULDER = 160
const SHOVEY_FERN = 161
const SHOVEY_FOREST_FLOOR = 162
const SHOVEY_CAVE_FLOOR = 163
const SHOVEY_CAVE_WALL = 164
const SHOVEY_CRYSTALS = 165
const SHOVEY_LAVA = 166
const SHOVEY_EVENT_NONE = 0
const SHOVEY_EVENT_PUSH = 1
const SHOVEY_EVENT_PIT = 2
const SHOVEY_EVENT_GOAL = 3
const SHOVEY_EVENT_PICKUP = 4
const SHOVEY_EVENT_DOOR = 5
const SHOVEY_EVENT_TELEPORT = 6
const SHOVEY_EVENT_SHOT = 7
const SHOVEY_EVENT_WON = 8
const SHOVEY_EVENT_LOST = 9
const SHOVEY_RULES_ACTIONS = 60000
const SHOVEY_RULES_TRACE_BYTES = 240000

var shovey_enter int32 = -1

func shoveyRulesShoveyNeighbor(position int32, direction int32) int32 {
	if position < 0 || position >= 240 {
		return -1
	}
	if direction == 0 && position%12 > 0 {
		return position - 1
	}
	if direction == 1 && position >= 12 {
		return position - 12
	}
	if direction == 2 && position%12 < 11 {
		return position + 1
	}
	if direction == 3 && position < 228 {
		return position + 12
	}
	return -1
}

func shoveyRulesShoveyBallColor(kind int32) int32 {
	if kind >= 1 && kind <= 3 {
		return kind
	}
	if kind >= 44 && kind <= 46 {
		return kind - 40
	}
	return -1
}

func shoveyRulesShoveyPitColor(kind int32) int32 {
	if kind >= 4 && kind <= 6 {
		return kind - 3
	}
	if kind >= 47 && kind <= 49 {
		return kind - 43
	}
	return -1
}

func shoveyRulesShoveyPaintColor(kind int32) int32 {
	if kind >= 15 && kind <= 17 {
		return kind - 14
	}
	if kind >= 50 && kind <= 52 {
		return kind - 46
	}
	return -1
}

func shoveyRulesShoveyBallForColor(color int32) int32 {
	if color >= 1 && color <= 3 {
		return color
	}
	if color >= 4 && color <= 6 {
		return color + 40
	}
	return -1
}

func shoveyRulesShoveyColorBlock(kind int32) bool {
	return (kind >= 36 && kind <= 38) || (kind >= 53 && kind <= 55)
}

func shoveyRulesShoveyColorRest(kind int32) bool {
	return kind == 36 || kind == 53
}

func shoveyRulesShoveyGoalBlock(kind int32) int32 {
	if kind == 39 {
		return 36
	}
	if kind == 143 {
		return 37
	}
	if kind == 144 {
		return 38
	}
	if kind == 145 {
		return 53
	}
	if kind == 146 {
		return 54
	}
	if kind == 147 {
		return 55
	}
	return -1
}

func shoveyRulesShoveyColorGoal(kind int32) bool {
	return shoveyRulesShoveyGoalBlock(kind) >= 0
}

func shoveyRulesShoveyGoalDone(ground int32, object int32) bool {
	value_0 := false
	if ground == 39 {
		value_0 = shoveyRulesShoveyColorRest(object)
	} else {
		value_0 = object == shoveyRulesShoveyGoalBlock(ground)
	}
	return value_0
}

func shoveyRulesShoveyCellKind(kind int32) bool {
	return kind >= 0 && kind <= 134 || shoveyRulesShoveyColorGoal(kind) || kind == 148 || kind == 141 || kind == 149 || shoveyRulesShoveyMirror(kind) || shoveyRulesShoveyLaserEmitter(kind) || kind == 156 || kind == 167 || kind == 168 || shoveyRulesShoveyShooter(kind)

}

func shoveyRulesShoveyHome(kind int32) bool {
	return kind == 7 || kind == 148
}

func shoveyRulesShoveyMaterialFloor(kind int32) bool {
	return kind >= 99 && kind <= 103
}

func shoveyRulesShoveyDecorFloor(kind int32) bool {
	return kind >= 57 && kind <= 61 || shoveyRulesShoveyMaterialFloor(kind)

}

func shoveyRulesShoveyBlockingDecoration(kind int32) bool {
	return kind == 84 || kind == 106 || kind == 122 || (kind >= 139 && kind <= 142 && kind != 141) || (kind >= 158 && kind <= 160) || kind == 165
}

func shoveyRulesShoveySolidDecor(kind int32) bool {
	return (kind >= 62 && kind <= 64) || kind == 76 || shoveyRulesShoveyBlockingDecoration(kind) || (kind >= 95 && kind <= 98) || kind == 164
}

func shoveyRulesShoveyMirror(kind int32) bool {
	return kind == 150 || kind == 151
}

func shoveyRulesShoveyLaserEmitter(kind int32) bool {
	return kind >= 152 && kind <= 155
}

func shoveyRulesShoveyShooter(kind int32) bool {
	return kind >= 169 && kind <= 172
}

func shoveyRulesShoveyDrop(kind int32) bool {
	return kind == 65 || kind == 166
}

func shoveyRulesShoveyMossColor(kind int32) int32 {
	if kind == 14 {
		return 0
	}
	if kind >= 127 && kind < 131 {
		return (kind - 127) + 1
	}
	return -1
}

func shoveyRulesShoveyButtonColor(kind int32) int32 {
	if kind == 13 {
		return 0
	}
	if kind >= 131 && kind <= 134 {
		return (kind - 131) + 1
	}
	return -1
}

func shoveyRulesShoveyGateStartsOpen(kind int32) bool {
	return kind >= 123 && kind <= 126
}

func shoveyRulesShoveyGateColor(kind int32) int32 {
	if kind == 92 {
		return 0
	}
	if shoveyRulesShoveyGateStartsOpen(kind) {
		return kind - 123
	}
	if kind >= 107 && kind <= 113 && (kind-107)%3 == 0 {
		return 1 + ((kind - 107) / 3)
	}
	return -1
}

func shoveyRulesShoveyLeverColor(kind int32) int32 {
	if kind == 93 || kind == 94 {
		return 0
	}
	if kind >= 108 && kind <= 115 && (kind-108)%3 < 2 {
		return 1 + ((kind - 108) / 3)
	}
	return -1
}

func shoveyRulesShoveyLever(kind int32) bool {
	return shoveyRulesShoveyLeverColor(kind) >= 0
}

func shoveyRulesShoveyLeverActive(kind int32) bool {
	return kind == 94 || (kind >= 108 && kind <= 115 && (kind-108)%3 == 1)
}

func shoveyRulesShoveyClosedDoor(kind int32) bool {
	return kind == 104 || (kind >= 116 && kind <= 120 && kind%2 == 0)
}

func shoveyRulesShoveyOpenDoor(kind int32) bool {
	return kind == 105 || (kind >= 117 && kind <= 121 && kind%2 == 1)
}

func shoveyRulesShoveyFish(kind int32) bool {
	return kind >= 89 && kind <= 91
}

func shoveyRulesShoveyAnimal(kind int32) bool {
	return kind == 82 || kind == 83 || kind == 88 || shoveyRulesShoveyFish(kind)

}

func shoveyRulesShoveyArrow(kind int32) int32 {
	if kind >= 66 && kind <= 69 {
		return kind - 66
	}
	return -1
}

func shoveyRulesShoveyColorPortal(kind int32) bool {
	return (kind >= 73 && kind <= 75) || (kind >= 85 && kind <= 87)
}

func shoveyRulesShoveyCrate(kind int32) bool {
	return kind == 9 || kind == 141
}

func shoveyRulesShoveyMovable(kind int32) bool {
	return shoveyRulesShoveyBallColor(kind) > 0 || shoveyRulesShoveyCrate(kind) || kind == 19 || kind == 28 || shoveyRulesShoveyColorBlock(kind) || kind == 40 || kind == 72 || shoveyRulesShoveyMirror(kind) || kind == 168
}

func shoveyRulesShoveyHasIce(game *ShoveyGame) bool {
	for at := int32(0); at <= 239; at++ {
		if game.Ground[at] == 70 {
			return true
		}
	}
	return false
}

func shoveyRulesShoveyDigit(octet uint8) int32 {
	if octet >= 48 && octet <= 57 {
		return int32((octet - 48))
	}
	if octet >= 97 && octet <= 102 {
		return int32((octet - 97)) + 10
	}
	return -1
}

func shoveyRulesShoveyByte(text string, at int32) int32 {
	if at < 0 || int64((at+1)) >= int64(len(text)) {
		return -1
	}
	high := shoveyRulesShoveyDigit(text[at])
	low := shoveyRulesShoveyDigit(text[(at + 1)])
	if high < 0 || low < 0 {
		return -1
	}
	return (high * 16) + low
}

func shoveyRulesShoveyTerrain(kind int32) bool {
	return kind == 0 || kind == 12 || shoveyRulesShoveyMossColor(kind) >= 0 || shoveyRulesShoveyPitColor(kind) > 0 || kind == 60 || kind == 61 || (kind >= 63 && kind <= 65) || kind == 70 || kind == 76 || kind == 77 || kind == 78 || (kind >= 95 && kind <= 103) || (kind >= 162 && kind <= 164) || kind == 166
}

func shoveyRulesShoveyTile(kind int32) bool {
	return shoveyRulesShoveyTerrain(kind) || (kind >= 57 && kind <= 59) || (kind >= 66 && kind <= 69) || kind == 62 || kind == 71
}

func shoveyRulesShoveyDecoration(kind int32) bool {
	return kind == 0 || (kind >= 57 && kind <= 59) || (kind >= 135 && kind <= 138) || kind == 161 || shoveyRulesShoveyBlockingDecoration(kind) || kind == 141
}

func shoveyRulesShoveyCosmeticTile(kind int32) bool {
	return kind == 0 || (kind >= 57 && kind <= 61) || kind == 77 || kind == 78 || shoveyRulesShoveyMaterialFloor(kind) || kind == 162 || kind == 163
}

func shoveyRulesShoveyDefaultTile(kind int32) int32 {
	var value_0 int32
	if kind == 62 {
		value_0 = int32(12)
	} else {
		value_1 := shoveyRulesShoveyFish(kind)
		var value_2 int32
		if value_1 {
			value_2 = int32(64)
		} else {
			value_3 := shoveyRulesShoveyTerrain(kind)
			var value_4 int32
			if value_3 {
				value_4 = kind
			} else {
				var value_5 int32
				if kind == 7 {
					value_5 = int32(77)
				} else {
					var value_6 int32
					if kind == 148 || kind == 149 {
						value_6 = int32(64)
					} else {
						value_6 = int32(0)
					}
					value_5 = int32(value_6)
				}
				value_4 = int32(value_5)
			}
			value_2 = value_4
		}
		value_0 = value_2
	}
	return value_0
}

func shoveyRulesShoveyLoadData(game *ShoveyGame, level int32, data string) bool {
	if len(data) != 480 && len(data) != 960 && len(data) != 1440 {
		return false
	}
	*(game) = ShoveyGame{Level: level, Player: -1, Direction: 1, FinaleLevel: -1}
	{
		var range_first_4 int32 = 0
		var range_last_4 int32 = 239
		position := range_first_4
		for position <= range_last_4 {
			kind := shoveyRulesShoveyByte(data, position*2)
			var value_1 int32
			if len(data) >= 960 {
				value_1 = shoveyRulesShoveyByte(data, 480+(position*2))
			} else {
				value_1 = shoveyRulesShoveyDefaultTile(kind)
			}
			tile := value_1
			if !shoveyRulesShoveyCellKind(kind) || !shoveyRulesShoveyTile(tile) {
				return false
			}
			if shoveyRulesShoveyFish(kind) && tile != 64 {
				return false
			}
			value_8 := &(game.Tiles[position])
			var value_9 int32
			if tile == 62 {
				value_9 = int32(12)
			} else {
				var value_10 int32
				if tile == 71 {
					value_10 = int32(0)
				} else {
					value_10 = tile
				}
				value_9 = value_10
			}
			(*value_8) = value_9
			if !shoveyRulesShoveyCosmeticTile(tile) {
				game.Ground[position] = tile
			}
			if len(data) == 1440 {
				decoration := shoveyRulesShoveyByte(data, 960+(position*2))
				if decoration >= 79 && decoration <= 81 {
					decoration = 0
				}
				if !shoveyRulesShoveyDecoration(decoration) {
					return false
				}
				game.Decorations[position] = decoration
			}
			game.LightFrom[position] = 4
			if kind == 10 {
				game.Player = position
			} else if shoveyRulesShoveyMovable(kind) {
				game.Objects[position] = kind
			} else {
				if kind == 71 && (game.Tiles[position] == 12 || shoveyRulesShoveySolidDecor(game.Tiles[position])) {
					game.Ground[position] = 62
				} else if kind != 0 {
					game.Ground[position] = kind
				}
			}
			if game.Decorations[position] == 141 {
				if kind != 0 {
					return false
				}
				game.Objects[position] = 141
				game.Decorations[position] = 0
			}
			if shoveyRulesShoveyBlockingDecoration(game.Decorations[position]) {
				if kind != 0 {
					return false
				}
				game.Ground[position] = game.Decorations[position]
			}
			if position == range_last_4 {
				break
			}
			position++
		}
	}
	{
		var range_first_54 int32 = 0
		var range_last_54 int32 = 239
		position := range_first_54
		for position <= range_last_54 {
			if game.Objects[position] != 19 {
				if position == range_last_54 {
					break
				}
				position++
				continue
			}
			for side := int32(2); side <= 3; side++ {
				neighbor := shoveyRulesShoveyNeighbor(position, side)
				if neighbor >= 0 && game.Objects[neighbor] == 19 {
					return false
				}
			}
			if position == range_last_54 {
				break
			}
			position++
		}
	}
	return game.Player >= 0
}

func shoveyRulesShoveyDoorOpen(game *ShoveyGame, position int32) bool {
	if game.Objects[position] != 0 {
		return true
	}
	color := shoveyRulesShoveyMossColor(game.Ground[position])
	if color < 0 {
		return false
	}
	for at := int32(0); at <= 239; at++ {
		if shoveyRulesShoveyButtonColor(game.Ground[at]) == color && game.Objects[at] != 0 {
			return true
		}
	}
	return false
}

func shoveyRulesShoveyLeversActive(game *ShoveyGame, color int32) bool {
	{
		loop_view_0 := game.Ground[:240:240]
		loop_count_0 := int64(len(loop_view_0))
		var loop_cursor_0 int64 = 0
		for loop_cursor_0 < loop_count_0 {
			loop_index_0 := loop_cursor_0
			kind := loop_view_0[loop_index_0]
			if shoveyRulesShoveyLeverColor(kind) ==
				color && shoveyRulesShoveyLeverActive(kind) {
				return true
			}
			loop_cursor_0++
		}
	}
	return false
}

func shoveyRulesShoveyToggleLevers(game *ShoveyGame, color int32) {
	active := !shoveyRulesShoveyLeversActive(game, color)
	for at := int32(0); at <= 239; at++ {
		kind := game.Ground[at]
		if shoveyRulesShoveyLeverColor(kind) == color && shoveyRulesShoveyLeverActive(kind) != active {
			value_4 := &(game.Ground[at])
			var value_5 int32
			if active {
				value_5 = kind + 1
			} else {
				value_5 = kind - 1
			}
			(*value_4) = value_5
		}
	}
}

func shoveyRulesShoveyGateOpen(game *ShoveyGame, position int32) bool {
	if game.Objects[position] != 0 || game.Player == position {
		return true
	}
	color := shoveyRulesShoveyGateColor(game.Ground[position])
	if color < 0 {
		return false
	}
	starts_open := shoveyRulesShoveyGateStartsOpen(game.Ground[position])
	if shoveyRulesShoveyLeversActive(game, color) {
		return !starts_open
	}
	return starts_open
}

func shoveyRulesShoveyRemaining(game *ShoveyGame) int32 {
	var remaining int32 = 0
	for at := int32(0); at <= 239; at++ {
		object := game.Objects[at]
		ground := game.Ground[at]
		if shoveyRulesShoveyBallColor(object) > 0 || object == 19 || object == 28 || object == 40 || ground == 21 || ground == 56 || ground == 18 && !shoveyRulesShoveyCrate(object) || shoveyRulesShoveyColorGoal(ground) && !shoveyRulesShoveyGoalDone(ground, object) || ground == 29 || ground == 30 || ground == 156 && !shoveyRulesShoveyLaserLit(game, at) {
			remaining++
		}
	}
	return remaining
}

func shoveyRulesShoveyLaserReflect(mirror int32, direction int32) int32 {
	if mirror == 150 {
		return 3 - direction
	}
	var value_0 int32
	if direction%2 == 0 {
		value_0 = direction + 1
	} else {
		value_0 = direction - 1
	}
	return value_0
}

func shoveyRulesShoveyBeamStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	if game.Objects[at] != 0 {
		return true
	}
	if shoveyRulesShoveyMossColor(ground) >= 0 {
		return !shoveyRulesShoveyDoorOpen(game, at)
	}
	if shoveyRulesShoveyGateColor(ground) >= 0 {
		return !shoveyRulesShoveyGateOpen(game, at)
	}
	return ground == 12 || ground == 62 || ground == 63 || ground == 76 || (ground >= 95 && ground <= 98) || ground == 164 || shoveyRulesShoveyBlockingDecoration(ground) || shoveyRulesShoveyClosedDoor(ground) || shoveyRulesShoveyLever(ground) || shoveyRulesShoveyLaserEmitter(ground) || shoveyRulesShoveyShooter(ground) || ground == 34
}

func shoveyRulesShoveyBeamStep(game *ShoveyGame, at int32, direction *int32) int32 {
	if game.Ground[at] == 156 {
		return -1
	}
	next := shoveyRulesShoveyNeighbor(at, *(direction))
	if next < 0 {
		return -1
	}
	if game.Ground[next] == 156 {
		return next
	}
	mirror := game.Objects[next]
	if shoveyRulesShoveyMirror(mirror) {
		value_0 := direction
		(*value_0) = shoveyRulesShoveyLaserReflect(mirror, *(direction))
		return next
	}
	value_2 := shoveyRulesShoveyBeamStops(game, next)
	var value_3 int32
	if value_2 {
		value_3 = int32(-1)
	} else {
		value_3 = next
	}
	return value_3
}

func shoveyRulesShoveyLaserLit(game *ShoveyGame, receiver int32) bool {
	{
		var range_first_0 int32 = 0
		var range_last_0 int32 = 239
		source := range_first_0
		for source <= range_last_0 {
			emitter := game.Ground[source]
			if !shoveyRulesShoveyLaserEmitter(emitter) {
				if source == range_last_0 {
					break
				}
				source++
				continue
			}
			direction := emitter - 152
			at := source
			{
				var range_first_7 int32 = 0
				var range_last_7 int32 = 960
				step := range_first_7
				for step <= range_last_7 {
					at = shoveyRulesShoveyBeamStep(game, at, &direction)
					if at < 0 {
						break
					}
					if at == receiver {
						return true
					}
					if step == range_last_7 {
						break
					}
					step++
				}
			}
			if source == range_last_0 {
				break
			}
			source++
		}
	}
	return false
}

func shoveyRulesShoveyBeesCalm(game *ShoveyGame, position int32) bool {
	for side := int32(0); side <= 3; side++ {
		neighbor := shoveyRulesShoveyNeighbor(position, side)
		if neighbor >= 0 && game.Objects[neighbor] == 168 {
			return true
		}
	}
	return false
}

func shoveyRulesShoveyShooterPhase(game *ShoveyGame, at int32) int32 {
	phase := game.LightFrom[at]
	var value_0 int32
	if phase >= 0 && phase < 3 {
		value_0 = phase
	} else {
		value_0 = int32(0)
	}
	return value_0
}

func shoveyRulesShoveyEnemyShotStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	if game.Objects[at] != 0 {
		return true
	}
	if shoveyRulesShoveyMossColor(ground) >= 0 {
		return !shoveyRulesShoveyDoorOpen(game, at)
	}
	if shoveyRulesShoveyGateColor(ground) >= 0 {
		return !shoveyRulesShoveyGateOpen(game, at)
	}
	return ground == 12 || ground == 62 || ground == 63 || ground == 76 || (ground >= 95 && ground <= 98) || ground == 164 || shoveyRulesShoveyBlockingDecoration(ground) || shoveyRulesShoveyClosedDoor(ground) || shoveyRulesShoveyLever(ground) || shoveyRulesShoveyLaserEmitter(ground) || ground == 156 || shoveyRulesShoveyShooter(ground) || ground == 34
}

func shoveyRulesShoveyShootersStep(game *ShoveyGame) {
	if game.Won || game.Lost {
		return
	}
	{
		var range_first_3 int32 = 0
		var range_last_3 int32 = 239
		source := range_first_3
		for source <= range_last_3 {
			kind := game.Ground[source]
			if !shoveyRulesShoveyShooter(kind) {
				if source == range_last_3 {
					break
				}
				source++
				continue
			}
			phase := shoveyRulesShoveyShooterPhase(game, source) + 1
			if phase < 3 {
				game.LightFrom[source] = phase
				if source == range_last_3 {
					break
				}
				source++
				continue
			}
			game.LightFrom[source] = 0
			direction := kind - 169
			at := shoveyRulesShoveyNeighbor(source, direction)
			for at >= 0 && !shoveyRulesShoveyEnemyShotStops(game, at) {
				if at == game.Player {
					game.Lost = true
					break
				}
				at = shoveyRulesShoveyNeighbor(at, direction)
			}
			if source == range_last_3 {
				break
			}
			source++
		}
	}
}

func shoveyRulesShoveyFloorAllows(game *ShoveyGame, position int32, object int32) bool {
	if position < 0 || position >= 240 {
		return false
	}
	kind := game.Ground[position]
	if kind == 167 {
		return object != 168 && shoveyRulesShoveyBeesCalm(game, position)
	}
	if shoveyRulesShoveyAnimal(kind) {
		return false
	}
	player := object == 10
	if shoveyRulesShoveyClosedDoor(kind) {
		return player
	}
	if shoveyRulesShoveyOpenDoor(kind) {
		return true
	}
	if kind == 0 || shoveyRulesShoveyButtonColor(kind) >= 0 || kind == 18 || kind == 20 || kind == 29 || kind == 30 || kind == 31 || kind == 41 || kind == 42 || kind == 43 {
		return true
	}
	if shoveyRulesShoveyMossColor(kind) >= 0 {
		return shoveyRulesShoveyDoorOpen(game, position)
	}
	if shoveyRulesShoveyGateColor(kind) >= 0 {
		return shoveyRulesShoveyGateOpen(game, position)
	}
	if shoveyRulesShoveyDecorFloor(kind) || kind == 70 || kind == 71 {
		return true
	}
	if shoveyRulesShoveyDrop(kind) {
		return player
	}
	arrow := shoveyRulesShoveyArrow(kind)
	if arrow >= 0 {
		return shovey_enter < 0 || shovey_enter == arrow
	}
	if shoveyRulesShoveyColorPortal(kind) {
		return player
	}
	pit := shoveyRulesShoveyPitColor(kind)
	if pit > 0 {
		return player || shoveyRulesShoveyBallColor(object) == pit
	}
	if shoveyRulesShoveyPaintColor(kind) > 0 {
		return player || shoveyRulesShoveyBallColor(object) > 0
	}
	if shoveyRulesShoveyColorGoal(kind) {
		return player || shoveyRulesShoveyColorBlock(object)
	}
	if kind == 26 {
		return player && (game.Powers&8) == 0
	}
	if kind == 149 {
		return true
	}
	if kind == 7 || kind == 148 || kind == 8 || kind == 11 || kind == 21 || kind == 56 || kind == 25 || kind == 27 || kind == 33 || kind == 35 {
		return player
	}
	return false
}

func shoveyRulesShoveyCanEnter(game *ShoveyGame, position int32, object int32) bool {
	return position >= 0 && position < 240 && game.Objects[position] == 0 && shoveyRulesShoveyFloorAllows(game, position, object)

}

func shoveyRulesShoveyPush(game *ShoveyGame, from int32, direction int32) bool {
	object := game.Objects[from]
	to := shoveyRulesShoveyNeighbor(from, direction)
	if !shoveyRulesShoveyMovable(object) || object == 40 || to == game.Player {
		return false
	}
	if object == 72 && to >= 0 && game.Ground[to] == 62 && game.Objects[to] == 0 {
		game.Objects[from] = 0
		game.Ground[to] = 0
		game.Tiles[to] = 0
		return true
	}
	if shoveyRulesShoveyCrate(object) && to >= 0 && game.Ground[to] == 64 && game.Objects[to] == 0 {
		game.Objects[from] = 0
		game.Ground[to] = 149
		return true
	}
	shovey_enter = direction
	allowed := shoveyRulesShoveyCanEnter(game, to, object)
	shovey_enter = -1
	if !allowed {
		return false
	}
	ground := game.Ground[to]
	game.Objects[from] = 0
	if ground == 42 {
		game.Ground[to] = 23
	}
	if shoveyRulesShoveyPitColor(ground) == shoveyRulesShoveyBallColor(object) && shoveyRulesShoveyBallColor(object) > 0 {
		return true
	}
	paint := shoveyRulesShoveyPaintColor(ground)
	if paint > 0 && shoveyRulesShoveyBallColor(object) > 0 {
		object = shoveyRulesShoveyBallForColor(paint)
		game.Ground[to] = 0
	}
	if shoveyRulesShoveyColorBlock(object) {
		var value_15 int32
		if object <= 38 {
			value_15 = int32(38)
		} else {
			value_15 = int32(55)
		}
		last := value_15
		first := last - 2
		var value_16 int32
		if object == last {
			value_16 = first
		} else {
			value_16 = object + 1
		}
		object = value_16
	}
	game.Objects[to] = object
	if object == 19 {
		touching := false
		for side := int32(0); side <= 3; side++ {
			neighbor := shoveyRulesShoveyNeighbor(to, side)
			if neighbor >= 0 && game.Objects[neighbor] == 19 {
				touching = true
				game.Objects[neighbor] = 0
			}
		}
		if touching {
			game.Objects[to] = 0
		}
	}
	return true
}

func shoveyRulesShoveyShadowAdvance(game *ShoveyGame, direction int32) {
	var shadow int32 = -1
	for at := int32(0); at <= 239; at++ {
		if game.Objects[at] == 40 {
			shadow = at
			break
		}
	}
	if shadow < 0 {
		return
	}
	to := shoveyRulesShoveyNeighbor(shadow, (direction+2)%4)
	if to >= 0 && game.Objects[to] == 0 && game.Ground[to] == 0 {
		game.Objects[shadow] = 0
		shadow = to
		game.Objects[shadow] = 40
	}
	if shadow == game.Player {
		game.Objects[shadow] = 0
	}
}

func shoveyRulesShoveySensor(game *ShoveyGame, position int32) {
	another := false
	{
		var range_first_1 int32 = 0
		var range_last_1 int32 = 239
		at := range_first_1
		for at <= range_last_1 {
			if at != position && game.Ground[at] == 41 {
				another = true
			}
			if at == range_last_1 {
				break
			}
			at++
		}
	}
	if !another {
		game.Ground[position] = 41
		return
	}
	{
		var range_first_10 int32 = 0
		var range_last_10 int32 = 239
		at := range_first_10
		for at <= range_last_10 {
			if at == position || game.Ground[at] == 41 {
				value_1 := &(game.Ground[at])
				var value_2 int32
				if game.Objects[at] == 0 {
					value_2 = int32(23)
				} else {
					value_2 = int32(42)
				}
				(*value_1) = value_2
			}
			if at == range_last_10 {
				break
			}
			at++
		}
	}
}

func shoveyRulesShoveyStep(game *ShoveyGame, direction int32) bool {
	to := shoveyRulesShoveyNeighbor(game.Player, direction)
	if to < 0 {
		return false
	}
	if shoveyRulesShoveyLever(game.Ground[to]) {
		shoveyRulesShoveyToggleLevers(game, shoveyRulesShoveyLeverColor(game.Ground[to]))
		game.Moves++
		shoveyRulesShoveyShootersStep(game)
		return true
	}
	if game.Ground[to] == 34 && game.Keys > 0 {
		game.Keys--
		game.Ground[to] = 0
		return true
	}
	shovey_enter = direction
	entered := shoveyRulesShoveyFloorAllows(game, to, 10)
	shovey_enter = -1
	if !entered {
		return false
	}
	from := game.Player
	if game.Objects[to] != 0 && game.Objects[to] != 40 && !shoveyRulesShoveyPush(game, to, direction) {
		return false
	}
	kind := game.Ground[to]
	if shoveyRulesShoveyClosedDoor(kind) {
		game.Ground[to] = kind + 1
	}
	game.Player = to
	shoveyRulesShoveyShadowAdvance(game, direction)
	if kind == 8 || shoveyRulesShoveyColorPortal(kind) {
		var destination int32 = -1
		{
			var range_first_33 int32 = 0
			var range_last_33 int32 = 11
			x := range_first_33
			for x <= range_last_33 {
				{
					var range_first_34 int32 = 0
					var range_last_34 int32 = 19
					y := range_first_34
					for y <= range_last_34 {
						at := (y * 12) + x
						if at != to && game.Ground[at] == kind && game.Objects[at] == 0 {
							destination = at
							break
						}
						if y == range_last_34 {
							break
						}
						y++
					}
				}
				if destination >= 0 {
					break
				}
				if x == range_last_33 {
					break
				}
				x++
			}
		}
		if destination >= 0 {
			to = destination
			game.Player = to
			shoveyRulesShoveyShadowAdvance(game, direction)
			game.Teleports++
		}
	}
	game.Player = to
	game.Moves++
	if from != to && game.Ground[from] == 71 {
		game.Ground[from] = 65
	}
	if shoveyRulesShoveyDrop(kind) {
		game.Lost = true
	}
	if kind == 11 {
		game.Powers = game.Powers | 1
	}
	if kind == 25 {
		game.Powers = game.Powers | 2
		game.Ground[to] = 0
	}
	if kind == 26 {
		game.Powers = game.Powers | 8
		game.Ground[to] = 0
	}
	if kind == 35 {
		game.Powers = game.Powers | 16
		game.Ground[to] = 0
	}
	if kind == 21 || kind == 56 {
		game.Ground[to] = 0
	}
	if kind == 33 {
		game.Keys++
		game.Ground[to] = 0
	}
	if kind == 27 {
		if (game.Powers & 4) != 0 {
			game.Lost = true
		} else {
			game.Powers = game.Powers | 4
		}
	}
	if kind == 20 || kind == 41 {
		shoveyRulesShoveySensor(game, to)
	}
	if kind == 42 {
		game.Ground[to] = 23
	}
	if game.Ground[to] == 0 && (game.Powers&1) != 0 {
		game.Ground[to] = 11
	}
	if shoveyRulesShoveyHome(kind) && shoveyRulesShoveyRemaining(game) == 0 {
		game.Won = true
	}
	shoveyRulesShoveyShootersStep(game)
	return true
}

func shoveyRulesShoveyMove(game *ShoveyGame, direction int32) bool {
	if direction < 0 || direction > 3 || game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	if (game.Powers & 2) != 0 {
		direction = (direction + 2) % 4
	}
	game.Direction = direction
	slide := (game.Powers & 16) != 0
	ahead := shoveyRulesShoveyNeighbor(game.Player, direction)
	pushing := ahead >= 0 && (game.Objects[ahead] != 0 && game.Objects[ahead] != 40 || shoveyRulesShoveyLever(game.Ground[ahead]))
	changed := shoveyRulesShoveyStep(game, direction)
	if changed && !pushing {
		var visited [240]bool
		for !game.Won && !game.Lost && !visited[game.Player] {
			if !slide && game.Ground[game.Player] != 70 {
				break
			}
			visited[game.Player] = true
			next := shoveyRulesShoveyNeighbor(game.Player, direction)
			stop := next >= 0 && (game.Objects[next] != 0 && game.Objects[next] != 40 || shoveyRulesShoveyLever(game.Ground[next]))
			if !shoveyRulesShoveyStep(game, direction) || stop {
				break
			}
		}
	}
	return changed
}

func shoveyRulesShoveyMoveFrames(start *ShoveyGame, direction int32, frames []ShoveyGame) int32 {
	if len(frames) < 2 {
		return 0
	}
	game := *(start)
	if direction < 0 || direction > 3 || game.Won || game.Lost || game.Level == game.FinaleLevel {
		return 0
	}
	if (game.Powers & 2) != 0 {
		direction = (direction + 2) % 4
	}
	game.Direction = direction
	slide := (game.Powers & 16) != 0
	ahead := shoveyRulesShoveyNeighbor(game.Player, direction)
	pushing := ahead >= 0 && (game.Objects[ahead] != 0 && game.Objects[ahead] != 40 || shoveyRulesShoveyLever(game.Ground[ahead]))
	var count int32 = 0
	if !shoveyRulesShoveyStep(&game, direction) {
		return 0
	}
	frames[count] = game
	count++
	if !pushing {
		var visited [240]bool
		for !game.Won && !game.Lost && !visited[game.Player] {
			if !slide && game.Ground[game.Player] != 70 {
				break
			}
			visited[game.Player] = true
			next := shoveyRulesShoveyNeighbor(game.Player, direction)
			stop := next >= 0 && (game.Objects[next] != 0 && game.Objects[next] != 40 || shoveyRulesShoveyLever(game.Ground[next]))
			if !shoveyRulesShoveyStep(&game, direction) {
				break
			}
			if int64(count) < int64(len(frames)) {
				count++
			}
			frames[(count - 1)] = game
			if stop {
				break
			}
		}
	}
	return count
}

func shoveyRulesShoveyShotStops(game *ShoveyGame, at int32) bool {
	ground := game.Ground[at]
	object := game.Objects[at]
	if object == 28 {
		return false
	}
	return shoveyRulesShoveyBallColor(object) > 0 || shoveyRulesShoveyCrate(object) || object == 19 || shoveyRulesShoveyColorBlock(object) || object == 72 || ground == 12 || shoveyRulesShoveySolidDecor(ground) || shoveyRulesShoveyMossColor(ground) >= 0 || shoveyRulesShoveyLaserEmitter(ground) || ground == 156 || shoveyRulesShoveyShooter(ground) || ground == 26 || ground == 33 || ground == 34 || shoveyRulesShoveyGateColor(ground) >= 0 || shoveyRulesShoveyClosedDoor(ground) || shoveyRulesShoveyLever(ground)

}

func shoveyRulesShoveyFire(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel || (game.Powers&8) == 0 {
		return false
	}
	game.Powers = game.Powers & (-9)
	at := shoveyRulesShoveyNeighbor(game.Player, game.Direction)
	for at >= 0 && !shoveyRulesShoveyShotStops(game, at) {
		if game.Objects[at] == 28 {
			game.Objects[at] = 0
		}
		at = shoveyRulesShoveyNeighbor(at, game.Direction)
	}
	game.Moves++
	shoveyRulesShoveyShootersStep(game)
	return true
}

func shoveyRulesShoveyAnimalMix(value uint32) uint32 {
	mixed := (value ^ (value >> 16)) * 2146121005
	mixed = (mixed ^ (mixed >> 15)) * 2221713035
	return mixed ^ (mixed >> 16)
}

func shoveyRulesShoveyAnimalsTick(game *ShoveyGame) bool {
	if game.Won || game.Lost {
		return false
	}
	var seed uint32 = 2654435769
	{
		var range_first_4 int32 = 0
		var range_last_4 int32 = 239
		at := range_first_4
		for at <= range_last_4 {
			if shoveyRulesShoveyAnimal(game.Ground[at]) {
				seed = shoveyRulesShoveyAnimalMix(seed ^ uint32((((at * 137) + (game.Ground[at] * 17)) + game.LightFrom[at])))
			}
			if at == range_last_4 {
				break
			}
			at++
		}
	}
	var visited [240]bool
	{
		var range_first_10 int32 = 0
		var range_last_10 int32 = 239
		at := range_first_10
		for at <= range_last_10 {
			visited[at] = false
			if at == range_last_10 {
				break
			}
			at++
		}
	}
	moved := false
	{
		var range_first_14 int32 = 0
		var range_last_14 int32 = 239
		at := range_first_14
		for at <= range_last_14 {
			kind := game.Ground[at]
			if visited[at] || !shoveyRulesShoveyAnimal(kind) {
				if at == range_last_14 {
					break
				}
				at++
				continue
			}
			aquatic := shoveyRulesShoveyFish(kind)
			direction := game.LightFrom[at]
			var choices [4]int32
			var count int32 = 0
			var reverse int32 = -1
			{
				var range_first_24 int32 = 0
				var range_last_24 int32 = 3
				facing := range_first_24
				for facing <= range_last_24 {
					to := shoveyRulesShoveyNeighbor(at, facing)
					if to < 0 || to == game.Player || game.Objects[to] != 0 || visited[to] {
						if facing == range_last_24 {
							break
						}
						facing++
						continue
					}
					if aquatic {
						if game.Ground[to] != 64 || game.Tiles[to] != 64 {
							if facing == range_last_24 {
								break
							}
							facing++
							continue
						}
					} else if game.Ground[to] != 0 {
						if facing == range_last_24 {
							break
						}
						facing++
						continue
					}
					if direction >= 0 && direction <= 3 && facing == (direction+2)%4 {
						reverse = facing
						if facing == range_last_24 {
							break
						}
						facing++
						continue
					}
					choices[count] = facing
					count++
					if facing == range_last_24 {
						break
					}
					facing++
				}
			}
			if count == 0 && reverse >= 0 {
				choices[0] = reverse
				count = 1
			}
			if count == 0 {
				if at == range_last_14 {
					break
				}
				at++
				continue
			}
			choice := shoveyRulesShoveyAnimalMix(seed^uint32((((at+1)*131)+(kind*7)))) % uint32(count)
			facing := choices[int32(choice)]
			to := shoveyRulesShoveyNeighbor(at, facing)
			value_5 := &(game.Ground[at])
			var value_6 int32
			if aquatic {
				value_6 = int32(64)
			} else {
				value_6 = int32(0)
			}
			(*value_5) = value_6
			game.LightFrom[at] = 4
			game.Ground[to] = kind
			game.LightFrom[to] = facing
			visited[to] = true
			moved = true
			if at == range_last_14 {
				break
			}
			at++
		}
	}
	return moved
}

func shoveyRulesShoveyTick(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	moved := shoveyRulesShoveyBlocksTick(game)
	return shoveyRulesShoveyAnimalsTick(game) || moved
}

func shoveyRulesShoveyBlocksTick(game *ShoveyGame) bool {
	if game.Won || game.Lost || game.Level == game.FinaleLevel {
		return false
	}
	var occupied [240]bool
	var reserved [240]bool
	{
		var range_first_5 int32 = 0
		var range_last_5 int32 = 239
		at := range_first_5
		for at <= range_last_5 {
			occupied[at] = false
			reserved[at] = false
			if at == range_last_5 {
				break
			}
			at++
		}
	}
	{
		var range_first_9 int32 = 0
		var range_last_9 int32 = 239
		at := range_first_9
		for at <= range_last_9 {
			if game.Ground[at] == 29 {
				occupied[at] = true
			}
			if at == range_last_9 {
				break
			}
			at++
		}
	}
	moved := false
	{
		var range_first_15 int32 = 0
		var range_last_15 int32 = 239
		block := range_first_15
		for block <= range_last_15 {
			it_index := int64((block - range_first_15))
			_ = it_index
			if !occupied[block] {
				if block == range_last_15 {
					break
				}
				block++
				continue
			}
			direction := game.LightFrom[block]
			if direction == 4 {
				direction = 2
			}
			to := shoveyRulesShoveyNeighbor(block, direction)
			if to < 0 || occupied[to] || reserved[to] || game.Objects[to] != 0 || (game.Ground[to] != 30 && game.Ground[to] != 31) {
				to = -1
			}
			if to < 0 {
				order := ShoveyRulesTable0
				if direction == 1 || direction == 3 {
					order[0] = 2
					order[1] = 0
					order[2] = 3
					order[3] = 1
				}
				{
					var range_first_35 int32 = 30
					var range_last_35 int32 = 31
					terrain := range_first_35
					for terrain <= range_last_35 {
						it_index := int64((terrain - range_first_35))
						_ = it_index
						for _, next := range order {
							neighbor := shoveyRulesShoveyNeighbor(block, next)
							if neighbor >= 0 && !occupied[neighbor] && !reserved[neighbor] && game.Objects[neighbor] == 0 && game.Ground[neighbor] == terrain {
								game.LightFrom[block] = next
								break
							}
						}
						if game.LightFrom[block] != 4 && game.LightFrom[block] != direction {
							break
						}
						if terrain == range_last_35 {
							break
						}
						terrain++
					}
				}
				if game.LightFrom[block] == direction {
					game.Ground[block] = 31
				}
				moved = true
				if block == range_last_15 {
					break
				}
				block++
				continue
			}
			game.Ground[block] = 31
			game.Ground[to] = 29
			game.LightFrom[block] = 4
			game.LightFrom[to] = direction
			reserved[to] = true
			moved = true
			if block == range_last_15 {
				break
			}
			block++
		}
	}
	return moved
}

func shoveyRulesShoveyRulesCell(trace string, at int32, cell int32) bool {
	if at < 0 || int64((at+1)) >= int64(len(trace)) || cell < 0 || cell >= 240 {
		return false
	}
	return shoveyRulesShoveyByte(trace, at) == cell
}

func shoveyRulesShoveyRulesFrame(trace string, trace_at *int32, previous *ShoveyGame, next *ShoveyGame) bool {
	entrance := shoveyRulesShoveyNeighbor(previous.Player, next.Direction)
	if next.Teleports > previous.Teleports && entrance >= 0 && (previous.Ground[entrance] == 8 || shoveyRulesShoveyColorPortal(previous.Ground[entrance])) {
		if !shoveyRulesShoveyRulesCell(trace, *(trace_at), entrance) {
			return false
		}
		value_6 := trace_at
		(*value_6) += 2
		if !shoveyRulesShoveyRulesCell(trace, *(trace_at), next.Player) {
			return false
		}
		value_8 := trace_at
		(*value_8) += 2
	} else if previous.Player != next.Player {
		if !shoveyRulesShoveyRulesCell(trace, *(trace_at), next.Player) {
			return false
		}
		value_10 := trace_at
		(*value_10) += 2
	}
	*(previous) = *(next)
	return true
}

func shoveyRulesShoveyRulesVerify(level int32, entries string, actions string, trace string, moves int32) bool {
	if level < 1 || level > 4096 || len(actions) < 1 || len(actions) > 60000 || len(trace) < 2 || len(trace) > 240000 || int64(len(trace))%2 != 0 || moves < 1 {
		return false
	}
	var game ShoveyGame
	if !shoveyRulesShoveyLoadData(&game, level, entries) {
		return false
	}
	var trace_at int32 = 0
	if !shoveyRulesShoveyRulesCell(trace, trace_at, game.Player) {
		return false
	}
	trace_at += 2
	var frames [241]ShoveyGame
	for it_index := int64(0); it_index < int64(len(actions)); it_index++ {
		action := actions[it_index]
		before := game
		var count int32 = 1
		if action >= 48 && action <= 51 {
			direction := int32((action - 48))
			if (before.Powers&16) != 0 || before.Ground[before.Player] == 70 || shoveyRulesShoveyHasIce(&before) {
				count = shoveyRulesShoveyMoveFrames(&game, direction, frames[:241:241])
				if count == 0 {
					shoveyRulesShoveyMove(&game, direction)
					frames[0] = game
				} else {
					game = frames[(count - 1)]
				}
			} else {
				shoveyRulesShoveyMove(&game, direction)
				frames[0] = game
			}
		} else if action == 102 {
			shoveyRulesShoveyFire(&game)
			frames[0] = game
		} else if action == 116 {
			shoveyRulesShoveyTick(&game)
			frames[0] = game
		} else {
			return false
		}
		previous := before
		{
			value_10 := frames[0:count:count][:]
			loop_view_45 := value_10[:len(value_10):len(value_10)]
			loop_count_45 := int64(len(loop_view_45))
			var loop_cursor_45 int64 = 0
			for loop_cursor_45 < loop_count_45 {
				loop_index_45 := loop_cursor_45
				next := loop_view_45[loop_index_45]
				if !shoveyRulesShoveyRulesFrame(trace, &trace_at, &previous, &next) {
					return false
				}
				loop_cursor_45++
			}
		}
	}
	return int64(trace_at) == int64(len(trace)) && game.Moves == moves && game.Won && !game.Lost
}

var ShoveyRulesTable0 = [4]int32{3, 1, 2, 0}
