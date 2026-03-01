package activechecks

import "sort"

var registry = make(map[string]Plugin)

func Register(p Plugin) {
	registry[p.Type()] = p
}

func Get(pluginType string) (Plugin, bool) {
	p, ok := registry[pluginType]
	return p, ok
}

func List() []string {
	types := make([]string, 0, len(registry))
	for t := range registry {
		types = append(types, t)
	}
	sort.Strings(types)
	return types
}
