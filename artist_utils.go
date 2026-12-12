package main

import (
	"regexp"
	"strings"
)

var artistSplitRe = regexp.MustCompile(`(?i)\s*(?:&|,|;|/|\bfeat\.?\b|\bft\.?\b|\bfeaturing\b|\bwith\b|\bvs\.?\b|\bx\b)\s*`)

func extractArtists(rawArtist string, splitMulti bool) []string {
	if !splitMulti {
		clean := strings.ToLower(strings.TrimSpace(rawArtist))
		if clean == "" {
			return nil
		}
		return []string{clean}
	}

	parts := artistSplitRe.Split(rawArtist, -1)
	var clean []string
	seen := make(map[string]bool)

	for _, p := range parts {
		name := strings.ToLower(strings.TrimSpace(p))
		if name != "" && !seen[name] {
			seen[name] = true
			clean = append(clean, name)
		}
	}
	return clean
}
