// Package studio owns the workbench rules. It receives only the capabilities
// and public display data of authenticated routes, never keys or database rows.
package studio

import (
	"slices"
	"sort"
	"strings"
)

type VideoReference struct {
	Protocol     string `json:"protocol"`
	FrameRatio   string `json:"frame_ratio,omitempty"`
	Images       int    `json:"images"`
	Videos       int    `json:"videos"`
	Audios       int    `json:"audios"`
	MaxFiles     int    `json:"max_files"`
	MaxFileBytes int    `json:"max_file_bytes"`
}

type Model struct {
	PromptMaxChars int              `json:"prompt_max_chars,omitempty"`
	ID             string           `json:"id"`
	Capabilities   []string         `json:"capabilities"`
	Parameters     *ModelParameters `json:"parameters,omitempty"`
	VideoReference *VideoReference  `json:"video_reference,omitempty"`
}

type Group struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	Ratio       float64 `json:"ratio"`
	Models      []Model `json:"models"`
}

type Access struct {
	Description string
	Ratio       float64
}

// VideoOnly is present only for a route constrained by a provider rate card.
// An incomplete rate card must not advertise a usable video route.
type VideoOnly struct {
	Profile   ParameterProfile
	Reference VideoReference
}

type Capabilities struct {
	Video, Image, Text, Audio bool
}

type Route struct {
	Group, Model   string
	Capabilities   Capabilities
	Parameters     *ModelParameters
	VideoOnly      *VideoOnly
	VideoReference *VideoReference
}

type aggregate struct {
	capabilities   Capabilities
	parameters     *ModelParameters
	videoOnly      *VideoOnly
	videoReference *VideoReference
	ordinary       bool
}

// BuildCatalog unions capabilities per (group, model). Group membership must
// come from the current user; never infer it from a channel or a model label.
func BuildCatalog(access map[string]Access, routes []Route) []Group {
	byGroup := make(map[string]map[string]*aggregate)
	for _, r := range routes {
		name := strings.TrimSpace(r.Model)
		if _, ok := access[r.Group]; !ok || name == "" {
			continue
		}
		if v := r.VideoOnly; v != nil {
			p := v.Profile
			if len(p.Durations) == 0 || len(p.Resolutions) == 0 || len(p.Modes) == 0 {
				continue
			}
		}
		if byGroup[r.Group] == nil {
			byGroup[r.Group] = make(map[string]*aggregate)
		}
		a := byGroup[r.Group][name]
		if a == nil {
			a = &aggregate{}
			byGroup[r.Group][name] = a
		}
		if r.VideoOnly != nil {
			a.videoOnly = r.VideoOnly
			a.capabilities.Video = true
			continue
		}
		// Only advertise limits when every route for this group/model agrees.
		// A missing or different policy must stay ambiguous in either order.
		if !a.ordinary {
			a.videoReference = r.VideoReference
		} else if a.videoReference != nil && (r.VideoReference == nil || *a.videoReference != *r.VideoReference) {
			a.videoReference = nil
		}
		a.ordinary = true
		a.parameters = r.Parameters
		a.capabilities.Video = a.capabilities.Video || r.Capabilities.Video
		a.capabilities.Image = a.capabilities.Image || r.Capabilities.Image
		a.capabilities.Text = a.capabilities.Text || r.Capabilities.Text
		a.capabilities.Audio = a.capabilities.Audio || r.Capabilities.Audio
	}
	groups := make([]Group, 0, len(byGroup))
	for id, entries := range byGroup {
		group := Group{ID: id, Description: access[id].Description, Ratio: access[id].Ratio}
		for name, a := range entries {
			c := a.capabilities
			item := Model{ID: name, PromptMaxChars: PromptLimit(name, "video"), Parameters: a.parameters}
			if c.Video {
				item.Capabilities = append(item.Capabilities, "video")
			}
			if c.Image {
				item.Capabilities = append(item.Capabilities, "image")
			}
			if c.Text {
				item.Capabilities = append(item.Capabilities, "text")
			}
			if c.Audio {
				item.Capabilities = append(item.Capabilities, "audio")
			}
			if len(item.Capabilities) == 0 {
				continue
			}
			if !a.ordinary && a.videoOnly != nil {
				item.Parameters = &ModelParameters{Video: a.videoOnly.Profile}
				item.VideoReference = &a.videoOnly.Reference
			} else if a.videoOnly == nil && c.Video {
				item.VideoReference = a.videoReference
			}
			group.Models = append(group.Models, item)
		}
		if len(group.Models) > 0 {
			sort.Slice(group.Models, func(i, j int) bool { return group.Models[i].ID < group.Models[j].ID })
			groups = append(groups, group)
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups
}

func Allows(groups []Group, group, model, kind string) bool {
	for _, g := range groups {
		if g.ID != group {
			continue
		}
		for _, m := range g.Models {
			if m.ID == model {
				return slices.Contains(m.Capabilities, kind)
			}
		}
	}
	return false
}

func PromptLimit(name, kind string) int {
	if kind == "video" && name == "happywan" {
		return 5000
	}
	return 0
}
