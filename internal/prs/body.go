package prs

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"
)

// Sections holds the pull request body split into standard review headings.
type Sections struct {
	Summary    string `json:"summary,omitempty"`
	Refresher  string `json:"refresher,omitempty"`
	StoredData string `json:"stored_data,omitempty"`
	Surprise   string `json:"surprise,omitempty"`
	HateMost   string `json:"hate_most,omitempty"`
	ShowMe     string `json:"show_me,omitempty"`
	Plan       string `json:"plan,omitempty"`
	Port       string `json:"port,omitempty"`
	Staging    string `json:"staging,omitempty"`
	Body       string `json:"body,omitempty"`
}

// MediaItem is a demo video or image extracted from a pull request body.
type MediaItem struct {
	Kind    string `json:"kind"`
	Src     string `json:"src"`
	Alt     string `json:"alt,omitempty"`
	Title   string `json:"title,omitempty"`
	Caption string `json:"caption,omitempty"`
	Poster  string `json:"poster,omitempty"`
}

// DiagramItem is a fenced architecture map or Mermaid/Graphviz diagram from a pull request body.
type DiagramItem struct {
	Title   string          `json:"title,omitempty"`
	Caption string          `json:"caption,omitempty"`
	Format  string          `json:"format,omitempty"`
	Source  string          `json:"source,omitempty"`
	Arch    json.RawMessage `json:"arch,omitempty"`
}

// ParsedBody is the structured sections, media, and diagrams extracted from a pull request body.
type ParsedBody struct {
	Sections *Sections     `json:"sections,omitempty"`
	Media    []MediaItem   `json:"media,omitempty"`
	Diagrams []DiagramItem `json:"diagrams,omitempty"`
}

var (
	htmlCommentRe       = regexp.MustCompile(`(?s)<!--.*?-->`)
	trailerLineRe       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(?:-[A-Za-z0-9]+)+:[ \t]+\S.*$`)
	headingRe           = regexp.MustCompile(`^#{1,2}[ \t]+(.+?)[ \t#]*$`)
	subHeadingRe        = regexp.MustCompile(`^#{3,6}[ \t]+(.+?)[ \t#]*$`)
	fenceOpenRe         = regexp.MustCompile("^([ \t]*)(`{3,})[ \t]*([^`\\s]*)[ \t]*$")
	storedDataHeadingRe = regexp.MustCompile(`migrat|\bhow (?:the )?old\b|data[- ]location|stored data`)
	videoURLRe          = regexp.MustCompile(`(?i)^<?(https?://[^\s<>"]+\.(?:webm|mp4|mov|m4v)(?:[?#][^\s<>"]*)?)>?$`)
	mdImageRe           = regexp.MustCompile(`^!\[([^\]\n]*)\]\(\s*(?:<([^<>\n]+)>|([^\s()<>]+))(?:\s+"([^"\n]*)")?\s*\)$`)
	htmlTagRe           = regexp.MustCompile(`(?i)</?(?:a|b|br|code|del|details|div|em|h[1-6]|hr|i|img|ins|kbd|li|ol|p|picture|pre|source|span|strong|sub|summary|sup|table|tbody|td|th|thead|tr|ul)\b[^>]*>`)
	nothingRe           = regexp.MustCompile(`(?i)^(?:none|nothing|nothing differs?|nothing differed|no departures?|no deviations?(?: from the plan)?|n/a)\.?$`)
	protectedSpanRe     = regexp.MustCompile("`[^`\\n]+`|https?://[^\\s<>)\"']+")
	recordPrefixRe      = regexp.MustCompile(`(?i)\b(?:cc-?notes?|ccn|cci|record|card|lane|run|dispatch|ctx)[-#:\s]+[0-9a-f]{6,40}\b`)
	recordSlugRe        = regexp.MustCompile(`\b(?:card|task|note|run|ctx|lane)-[a-z0-9]{4,}\b`)
	emptyParensRe       = regexp.MustCompile(`[ \t]*\(\s*[,;/\s]*\)`)
	innerSpaceRe        = regexp.MustCompile(`(\S)[ \t]{2,}`)
	multiBlankRe        = regexp.MustCompile(`\n{3,}`)
)

type rawSection struct {
	key     string
	heading string
	lines   []string
}

// ParseBody splits a GitHub pull request body into ccu-compatible review sections,
// demo video and image media items, and fenced arch/mermaid/dot diagrams.
func ParseBody(body string) ParsedBody {
	cleaned := cleanRawBody(body)
	if cleaned == "" {
		return ParsedBody{}
	}

	rawSections := splitSections(cleaned)
	var (
		sections         Sections
		showMeVideos     []MediaItem
		otherVideos      []MediaItem
		showMeImages     []MediaItem
		otherImages      []MediaItem
		diagrams         []DiagramItem
		fullParts        = make([]string, 0, len(rawSections))
		hasExtraContent  bool
		hasNamedSections bool
	)

	for _, sec := range rawSections {
		field := sectionField(sec.key)
		prose, vids, imgs, diags := extractSection(sec.lines)
		if field == "show_me" {
			showMeVideos = append(showMeVideos, vids...)
			showMeImages = append(showMeImages, imgs...)
		} else {
			otherVideos = append(otherVideos, vids...)
			otherImages = append(otherImages, imgs...)
		}
		diagrams = append(diagrams, diags...)

		prose = cleanProse(prose)
		if prose != "" {
			if sec.heading != "" {
				fullParts = append(fullParts, sec.heading+"\n"+prose)
			} else {
				fullParts = append(fullParts, prose)
			}
		}

		if field == "" {
			if prose != "" {
				hasExtraContent = true
			}
			continue
		}
		if prose == "" || nothingRe.MatchString(prose) {
			continue
		}
		if assignSection(&sections, field, prose) {
			hasNamedSections = true
		}
	}

	media := assembleMedia(showMeVideos, otherVideos, showMeImages, otherImages)

	if hasExtraContent || !hasNamedSections {
		sections.Body = strings.TrimSpace(strings.Join(fullParts, "\n\n"))
	}

	var out ParsedBody
	if !sections.empty() {
		out.Sections = &sections
	}
	if len(media) > 0 {
		out.Media = media
	}
	if len(diagrams) > 0 {
		out.Diagrams = diagrams
	}
	return out
}

func (s Sections) empty() bool {
	return s.Summary == "" && s.Refresher == "" && s.StoredData == "" &&
		s.Surprise == "" && s.HateMost == "" && s.ShowMe == "" &&
		s.Plan == "" && s.Port == "" && s.Staging == "" && s.Body == ""
}

func cleanRawBody(body string) string {
	s := strings.ReplaceAll(body, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = htmlCommentRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	return stripTrailers(s)
}

func stripTrailers(s string) string {
	idx := strings.LastIndex(s, "\n\n")
	if idx < 0 {
		return s
	}
	tail := strings.TrimSpace(s[idx+2:])
	if tail == "" {
		return strings.TrimSpace(s[:idx])
	}
	for line := range strings.SplitSeq(tail, "\n") {
		if !trailerLineRe.MatchString(strings.TrimSpace(line)) {
			return s
		}
	}
	return strings.TrimSpace(s[:idx])
}

func splitSections(body string) []rawSection {
	lines := strings.Split(body, "\n")
	sections := []rawSection{{key: ""}}
	inFence := false
	fenceTicks := 0

	for _, line := range lines {
		if inFence {
			sections[len(sections)-1].lines = append(sections[len(sections)-1].lines, line)
			if isClosingFence(line, fenceTicks) {
				inFence = false
				fenceTicks = 0
			}
			continue
		}
		if m := fenceOpenRe.FindStringSubmatch(line); m != nil {
			inFence = true
			fenceTicks = len(m[2])
			sections[len(sections)-1].lines = append(sections[len(sections)-1].lines, line)
			continue
		}
		trimmed := strings.TrimSpace(line)
		if m := headingRe.FindStringSubmatch(trimmed); m != nil {
			sections = append(sections, rawSection{key: normalizeHeading(m[1]), heading: trimmed})
			continue
		}
		sections[len(sections)-1].lines = append(sections[len(sections)-1].lines, line)
	}
	return sections
}

func normalizeHeading(h string) string {
	h = strings.TrimSpace(h)
	h = strings.TrimRight(h, ":")
	h = strings.ToLower(strings.TrimSpace(h))
	return strings.ReplaceAll(h, "\u2019", "'")
}

func sectionField(key string) string {
	switch key {
	case "summary":
		return "summary"
	case "refresher", "eli5", "in plain words", "context":
		return "refresher"
	case "biggest surprise":
		return "surprise"
	case "what you'll hate most", "what you will hate most", "what you'll hate the most":
		return "hate_most"
	case "show me":
		return "show_me"
	case "against the plan", "differs from the plan", "plan deviations":
		return "plan"
	case "port":
		return "port"
	case "staging":
		return "staging"
	}
	if key != "" && storedDataHeadingRe.MatchString(key) {
		return "stored_data"
	}
	return ""
}

func assignSection(s *Sections, field, value string) bool {
	var dst *string
	switch field {
	case "summary":
		dst = &s.Summary
	case "refresher":
		dst = &s.Refresher
	case "stored_data":
		dst = &s.StoredData
	case "surprise":
		dst = &s.Surprise
	case "hate_most":
		dst = &s.HateMost
	case "show_me":
		dst = &s.ShowMe
	case "plan":
		dst = &s.Plan
	case "port":
		dst = &s.Port
	case "staging":
		dst = &s.Staging
	default:
		return false
	}
	if *dst == "" {
		*dst = value
	}
	return true
}

func extractSection(lines []string) (string, []MediaItem, []MediaItem, []DiagramItem) {
	var (
		proseLines     []string
		videos         []MediaItem
		images         []MediaItem
		diagrams       []DiagramItem
		pendingHeading string
	)

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if m := fenceOpenRe.FindStringSubmatch(line); m != nil {
			ticks := len(m[2])
			lang := strings.ToLower(m[3])
			start := i
			var block []string
			i++
			for i < len(lines) && !isClosingFence(lines[i], ticks) {
				block = append(block, lines[i])
				i++
			}
			code := strings.TrimSpace(strings.Join(block, "\n"))
			if diag, ok := parseDiagramFence(lang, code, pendingHeading); ok {
				diagrams = append(diagrams, diag)
				if pendingHeading != "" {
					proseLines = popHeadingLine(proseLines, pendingHeading)
				}
				pendingHeading = ""
				continue
			}
			pendingHeading = ""
			end := min(i+1, len(lines))
			proseLines = append(proseLines, lines[start:end]...)
			continue
		}

		if m := videoURLRe.FindStringSubmatch(trimmed); m != nil {
			item := MediaItem{Kind: "video", Src: m[1]}
			if i+1 < len(lines) {
				next := strings.TrimSpace(lines[i+1])
				if isCaptionLine(next) {
					item.Caption = trimEmphasis(next)
					i++
				}
			}
			videos = append(videos, item)
			pendingHeading = ""
			continue
		}

		if m := mdImageRe.FindStringSubmatch(trimmed); m != nil {
			src := cmp.Or(m[2], m[3])
			if strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
				alt := strings.TrimSpace(m[1])
				title := strings.TrimSpace(m[4])
				images = append(images, MediaItem{
					Kind:    "image",
					Src:     src,
					Alt:     alt,
					Caption: cmp.Or(title, alt),
				})
				pendingHeading = ""
				continue
			}
		}

		if m := subHeadingRe.FindStringSubmatch(trimmed); m != nil {
			pendingHeading = strings.TrimSpace(m[1])
			proseLines = append(proseLines, line)
			continue
		}

		if trimmed != "" {
			pendingHeading = ""
		}
		proseLines = append(proseLines, line)
	}

	return strings.TrimSpace(strings.Join(proseLines, "\n")), videos, images, diagrams
}

func popHeadingLine(lines []string, heading string) []string {
	idx := len(lines) - 1
	for idx >= 0 && strings.TrimSpace(lines[idx]) == "" {
		idx--
	}
	if idx < 0 {
		return lines
	}
	m := subHeadingRe.FindStringSubmatch(strings.TrimSpace(lines[idx]))
	if m != nil && strings.TrimSpace(m[1]) == heading {
		return lines[:idx]
	}
	return lines
}

func isClosingFence(line string, ticks int) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < ticks {
		return false
	}
	for _, r := range trimmed {
		if r != '`' {
			return false
		}
	}
	return true
}

func isCaptionLine(trimmed string) bool {
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
		return false
	}
	return !videoURLRe.MatchString(trimmed) && !mdImageRe.MatchString(trimmed)
}

func trimEmphasis(s string) string {
	for _, mark := range []string{"*", "_"} {
		if len(s) >= 2 && strings.HasPrefix(s, mark) && strings.HasSuffix(s, mark) && !strings.HasPrefix(s, mark+mark) {
			return strings.TrimSpace(s[1 : len(s)-1])
		}
	}
	return s
}

func parseDiagramFence(lang, code, title string) (DiagramItem, bool) {
	if code == "" {
		return DiagramItem{}, false
	}
	switch lang {
	case "arch", "arch-map", "json":
		if !isArchDoc(code) {
			return DiagramItem{}, false
		}
		return DiagramItem{Title: title, Arch: json.RawMessage(code)}, true
	case "mermaid":
		return DiagramItem{Title: title, Format: "mermaid", Source: code}, true
	case "dot", "graphviz":
		return DiagramItem{Title: title, Format: "dot", Source: code}, true
	default:
		return DiagramItem{}, false
	}
}

func isArchDoc(code string) bool {
	var probe struct {
		Arch  int               `json:"arch"`
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(code), &probe); err != nil {
		return false
	}
	return probe.Arch == 1 && len(probe.Nodes) > 0
}

func assembleMedia(showMeVideos, otherVideos, showMeImages, otherImages []MediaItem) []MediaItem {
	videos := dedupeMedia(append(showMeVideos, otherVideos...))
	images := dedupeMedia(append(showMeImages, otherImages...))

	if len(videos) > 0 && len(images) > 0 {
		kept := make([]MediaItem, 0, len(images))
		for _, img := range images {
			if isPosterImage(img) && attachPoster(videos, img.Src) {
				continue
			}
			kept = append(kept, img)
		}
		images = kept
	}

	out := make([]MediaItem, 0, len(videos)+len(images))
	out = append(out, videos...)
	out = append(out, images...)
	return out
}

func isPosterImage(img MediaItem) bool {
	label := strings.ToLower(img.Alt + " " + img.Caption)
	return strings.Contains(label, "poster")
}

func attachPoster(videos []MediaItem, src string) bool {
	for i := range videos {
		if videos[i].Poster == "" {
			videos[i].Poster = src
			return true
		}
	}
	return false
}

func dedupeMedia(items []MediaItem) []MediaItem {
	seen := make(map[string]bool, len(items))
	out := make([]MediaItem, 0, len(items))
	for _, it := range items {
		if it.Src == "" || seen[it.Src] {
			continue
		}
		seen[it.Src] = true
		out = append(out, it)
	}
	return out
}

func cleanProse(text string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inFence := false
	fenceTicks := 0

	for _, line := range lines {
		if inFence {
			out = append(out, line)
			if isClosingFence(line, fenceTicks) {
				inFence = false
				fenceTicks = 0
			}
			continue
		}
		if m := fenceOpenRe.FindStringSubmatch(line); m != nil {
			inFence = true
			fenceTicks = len(m[2])
			out = append(out, line)
			continue
		}
		out = append(out, cleanProseLine(line))
	}

	joined := strings.TrimSpace(strings.Join(out, "\n"))
	joined = multiBlankRe.ReplaceAllString(joined, "\n\n")
	return joined
}

func cleanProseLine(line string) string {
	locs := protectedSpanRe.FindAllStringIndex(line, -1)
	if len(locs) == 0 {
		return strings.TrimRight(stripUnprotected(line), " \t")
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		b.WriteString(stripUnprotected(line[last:loc[0]]))
		b.WriteString(line[loc[0]:loc[1]])
		last = loc[1]
	}
	b.WriteString(stripUnprotected(line[last:]))
	return strings.TrimRight(b.String(), " \t")
}

func stripUnprotected(s string) string {
	s = htmlTagRe.ReplaceAllString(s, "")
	s = recordPrefixRe.ReplaceAllString(s, "")
	s = recordSlugRe.ReplaceAllString(s, "")
	s = emptyParensRe.ReplaceAllString(s, "")
	s = innerSpaceRe.ReplaceAllString(s, "$1 ")
	return s
}
