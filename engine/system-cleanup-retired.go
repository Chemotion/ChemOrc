package engine

import (
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// RetiredCandidate is a retired instance cleanup suggests removing (item
// 51), with the space that frees: its volumes and the images only it uses
// (which the image cleanup then offers).
type RetiredCandidate struct {
	GivenName   string   `json:"givenName"`
	Internal    string   `json:"internal"`
	Since       string   `json:"since"`
	ReplacedBy  string   `json:"replacedBy"`
	Volumes     []string `json:"volumes"`
	VolumeBytes int64    `json:"volumeBytes"`
	Images      []string `json:"images"`
	ImageBytes  int64    `json:"imageBytes"`
}

// Bytes is the space removing the retired instance (and then its images)
// frees, as far as it is known.
func (r RetiredCandidate) Bytes() int64 { return r.VolumeBytes + r.ImageBytes }

// volumeBytes measures a Docker volume (a seam for tests).
var volumeBytes = core.VolumeBytes

// ListRetiredCandidates lists the retired instances, by name, with what
// removing them frees.
func ListRetiredCandidates() []RetiredCandidate {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	refs := CurrentImageRefs()
	var sizes map[string]int64
	if images, errImages := hostImages(); errImages == nil {
		sizes = map[string]int64{}
		for _, img := range images {
			for _, ref := range imageRefs(img) {
				sizes[ref] = img.Size
			}
		}
	}
	var list []RetiredCandidate
	for givenName, inst := range instances {
		if inst.Retired == nil {
			continue
		}
		c := RetiredCandidate{GivenName: givenName, Internal: inst.Name, Since: inst.Retired.Since, ReplacedBy: inst.Retired.ReplacedBy}
		_, volumes := portingNames(inst.Name)
		for _, v := range volumes {
			c.Volumes = append(c.Volumes, v)
			c.VolumeBytes += volumeBytes(v)
		}
		slices.Sort(c.Volumes)
		by := core.ImageByInstance + ":" + givenName
		for image, users := range refs {
			if len(users) == 1 && users[0] == by {
				c.Images = append(c.Images, image)
				c.ImageBytes += sizes[image]
			}
		}
		slices.Sort(c.Images)
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b RetiredCandidate) int { return strings.Compare(a.GivenName, b.GivenName) })
	return list
}
