package botcopy

import (
	"github.com/mrjvadi/products/kit/bottext"
)

// joinTexts are the forced-join wall.
func joinTexts() []bottext.Text {
	return []bottext.Text{
		filed(groupStart, "join.wall"),
		filed(groupStart, "join.still"),
		filed(groupStart, "join.broken", words("title", 128)),
	}
}

func joinScreens() []bottext.Screen {
	channel, done := button("join.channel", ""), button("join.done", "home")
	channel.Fixed, channel.Why = true, bottext.LockJoin
	done.Fixed, done.Why = true, bottext.LockJoin
	buttons := [][]bottext.Button{{channel}, {done},
		row(services())}
	return []bottext.Screen{screen("join_wall", "join.wall", buttons...), screen("join_still", "join.still", buttons...)}
}
