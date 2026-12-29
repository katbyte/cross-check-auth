package cli

import (
	"maps"
	"slices"

	"github.com/katbyte/cross-check-auth/lib/plugins"
	"github.com/katbyte/cross-check-auth/lib/plugins/emby"
	"github.com/katbyte/cross-check-auth/lib/plugins/jellyfin"
)

// plugged is every plug-in the program has, by the name --kind takes. A new kind of server is a folder under lib/plugins and a line here.
var plugged = map[string]func(plugins.Options) plugins.Plugin{
	emby.Name:     func(o plugins.Options) plugins.Plugin { return emby.New(o) },
	jellyfin.Name: func(o plugins.Options) plugins.Plugin { return jellyfin.New(o) },
}

// kindNames is the names --kind takes, in order.
var kindNames = slices.Sorted(maps.Keys(plugged))
