// Package medianame reads what a file's name and caption say about it: the
// title, season, episode, quality and codec. What they do not say stays
// unknown; nothing is guessed.
package medianame

import (
	"regexp"
	"strconv"
	"strings"
)

// Info is what could be read. Zero values mean unknown.
type Info struct {
	Title   string // lower case, single spaces
	Season  int
	Episode int
	Quality int  // 480, 720, 1080 or 2160
	HEVC    bool // x265 / HEVC
}

// Parse reads a file name and a caption. The file name is preferred; the
// caption's first line fills what the name leaves out. Where both state a
// season, episode or quality and disagree, that field is unknown.
func Parse(fileName, caption string) Info {
	name := read(stripExt(fileName))
	first, _, _ := strings.Cut(strings.TrimSpace(caption), "\n")
	text := read(first)
	// Season, episode and quality are often on a later line of a caption.
	whole := read(caption)

	out := Info{
		Title:   name.Title,
		Season:  agree(name.Season, pick(text.Season, whole.Season)),
		Episode: agree(name.Episode, pick(text.Episode, whole.Episode)),
		Quality: agree(name.Quality, pick(text.Quality, whole.Quality)),
		HEVC:    name.HEVC || whole.HEVC,
	}
	if out.Title == "" {
		out.Title = text.Title
	}
	return out
}

func pick(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

func agree(a, b int) int {
	switch {
	case a == 0:
		return b
	case b == 0 || a == b:
		return a
	}
	return 0
}

var (
	digitFold = strings.NewReplacer(
		"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
		"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
		"ي", "ی", "ك", "ک", "\u200c", " ")
	noiseRE = regexp.MustCompile(`(?i)https?://\S+|t\.me/\S+|@\w+|www\.\S+`)
	codecRE = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(x[ ._]?265|h[ ._]?265|hevc)(?:$|[^a-z0-9])`)
	sepRE   = regexp.MustCompile(`[^\p{L}\p{N}]+`)

	// Each pattern runs on the normalised text, where words are separated by
	// one space and padded with one at each end.
	seasonEpisodeRE = []*regexp.Regexp{
		regexp.MustCompile(` s(\d{1,2}) ?e(\d{1,4}) `),
		regexp.MustCompile(` (\d{1,2})x(\d{2,3}) `),
	}
	seasonRE  = regexp.MustCompile(` (?:season|فصل) ?(\d{1,2}) | s(\d{1,2}) `)
	episodeRE = regexp.MustCompile(` (?:episode|ep|قسمت) ?(\d{1,4}) | e(\d{2,4}) `)
	qualityRE = regexp.MustCompile(` (480|720|1080|2160) ?p | (4k) | کیفیت (480|720|1080|2160) `)
	// Words that end a title: what follows describes the release.
	releaseRE = regexp.MustCompile(` (?:bluray|brrip|bdrip|web dl|webdl|webrip|hdtv|hdrip|dvdrip|10bit|uhd|x264|h264|x265|h265|hevc|کیفیت|دوبله|زیرنویس) `)
)

// Words that introduce a title without being part of it.
var leading = []string{"دانلود", "سریال", "فیلم", "انیمیشن", "انیمه", "مستند", "movie", "series"}

// junk are the names cameras, phones and apps give files.
var junk = map[string]bool{
	"img": true, "vid": true, "video": true, "photo": true, "image": true, "audio": true, "voice": true,
	"file": true, "document": true, "doc": true, "dsc": true, "pxl": true, "mov": true, "animation": true,
	"whatsapp video": true, "whatsapp image": true, "telegram": true, "output": true, "new": true,
	"ویدیو": true, "عکس": true, "فایل": true,
}

var extRE = regexp.MustCompile(`(?i)\.[a-z0-9]{2,4}$`)

func stripExt(name string) string {
	ext := extRE.FindString(name)
	// ".1080" or ".2021" at the end is not an extension.
	if ext == "" || strings.Trim(ext, ".0123456789pP") == "" {
		return name
	}
	return strings.TrimSuffix(name, ext)
}

func read(s string) Info {
	s = digitFold.Replace(noiseRE.ReplaceAllString(s, " "))
	var out Info
	out.HEVC = codecRE.MatchString(s)
	n := normalise(s)
	end := len(n)
	cut := func(loc []int) {
		if loc != nil && loc[0] < end {
			end = loc[0]
		}
	}
	for _, re := range seasonEpisodeRE {
		if m := re.FindStringSubmatchIndex(n); m != nil {
			out.Season, out.Episode = group(n, m, 1), group(n, m, 2)
			cut(m)
			break
		}
	}
	if m := seasonRE.FindStringSubmatchIndex(n); m != nil {
		out.Season = pick(out.Season, pick(group(n, m, 1), group(n, m, 2)))
		cut(m)
	}
	if m := episodeRE.FindStringSubmatchIndex(n); m != nil {
		out.Episode = pick(out.Episode, pick(group(n, m, 1), group(n, m, 2)))
		cut(m)
	}
	if m := qualityRE.FindStringSubmatchIndex(n); m != nil {
		out.Quality = pick(group(n, m, 1), group(n, m, 3))
		if m[4] >= 0 {
			out.Quality = 2160
		}
		cut(m)
	}
	cut(releaseRE.FindStringIndex(n))
	out.Title = title(n[:end])
	return out
}

// normalise lower-cases s and leaves only words, each between single spaces.
func normalise(s string) string {
	return " " + strings.TrimSpace(sepRE.ReplaceAllString(strings.ToLower(s), " ")) + " "
}

func group(s string, loc []int, i int) int {
	if loc[2*i] < 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[loc[2*i]:loc[2*i+1]])
	return n
}

func title(s string) string {
	words := strings.Fields(s)
	for len(words) > 0 && isLeading(words[0]) {
		words = words[1:]
	}
	t := strings.Join(words, " ")
	if isJunk(words) || len([]rune(t)) > 120 {
		return ""
	}
	return t
}

func isLeading(w string) bool {
	for _, l := range leading {
		if w == l {
			return true
		}
	}
	return false
}

// isJunk reports a name with nothing but numbers and camera words in it.
func isJunk(words []string) bool {
	var rest []string
	for _, w := range words {
		if strings.IndexFunc(w, func(r rune) bool { return r < '0' || r > '9' }) < 0 {
			continue
		}
		rest = append(rest, strings.TrimRight(w, "0123456789"))
	}
	return len(rest) == 0 || junk[strings.Join(rest, " ")] || (len(rest) > 0 && junk[rest[0]] && len(rest) < 3)
}
