package medianame

import "testing"

func TestRealFileNamesAreReadAndTheUnknownStaysUnknown(t *testing.T) {
	for _, tc := range []struct {
		name, caption string
		want          Info
	}{
		{"Breaking.Bad.S01E02.720p.BluRay.mkv", "", Info{Title: "breaking bad", Season: 1, Episode: 2, Quality: 720}},
		{"Breaking.Bad.S01E02.1080p.x265.mkv", "", Info{Title: "breaking bad", Season: 1, Episode: 2, Quality: 1080, HEVC: true}},
		{"The_Last_of_Us_s1e3_480p.mp4", "", Info{Title: "the last of us", Season: 1, Episode: 3, Quality: 480}},
		{"Friends 2x05 720p.avi", "", Info{Title: "friends", Season: 2, Episode: 5, Quality: 720}},
		{"Dune.Part.Two.2024.2160p.UHD.HEVC.mkv", "", Info{Title: "dune part two 2024", Quality: 2160, HEVC: true}},
		{"Oppenheimer 2023 4K H.265.mkv", "", Info{Title: "oppenheimer 2023", Quality: 2160, HEVC: true}},
		{"Dark - Season 2 Episode 4 [1080p] @MovieChannel.mkv", "", Info{Title: "dark", Season: 2, Episode: 4, Quality: 1080}},
		{"Shogun.E05.1080p.WEB-DL.mkv", "", Info{Title: "shogun", Episode: 5, Quality: 1080}},
		{"", "سریال پایتخت قسمت ۵ کیفیت ۱۰۸۰", Info{Title: "پایتخت", Episode: 5, Quality: 1080}},
		{"", "دانلود فیلم فروشنده ۷۲۰p\n@cinema", Info{Title: "فروشنده", Quality: 720}},
		{"", "سریال زخم کاری فصل ۲ قسمت ۱۲ کیفیت ۴۸۰", Info{Title: "زخم کاری", Season: 2, Episode: 12, Quality: 480}},
		{"", "شهرزاد - فصل ٣ - قسمت ٧ - ٧٢٠p", Info{Title: "شهرزاد", Season: 3, Episode: 7, Quality: 720}},
		{"", "مرد عنکبوتی\nکیفیت: ۱۰۸۰p x265", Info{Title: "مرد عنکبوتی", Quality: 1080, HEVC: true}},
		{"paytakht_720p.mp4", "پایتخت قسمت ۴", Info{Title: "paytakht", Episode: 4, Quality: 720}},
		{"show.E02.720p.mkv", "قسمت ۳", Info{Title: "show", Quality: 720}},
		{"IMG_1234.mp4", "", Info{}},
		{"VID_20240101_101010.mp4", "", Info{}},
		{"video_2024-05-01_22-10-11.mp4", "", Info{}},
		{"document.pdf", "", Info{}},
		{"", "", Info{}},
		{"12.mp4", "", Info{}},
		{"Interstellar.mkv", "", Info{Title: "interstellar"}},
		{"Some Movie 1080.mkv", "", Info{Title: "some movie 1080"}},
		{"wallpaper 1920x1080.jpg", "", Info{Title: "wallpaper 1920x1080"}},
		{"Lecture part 1.pdf", "", Info{Title: "lecture part 1"}},
		{"", "قسمت پنجم سریال", Info{Title: "قسمت پنجم سریال"}},
		{"", "https://t.me/channel/5\n@channel", Info{}},
	} {
		if got := Parse(tc.name, tc.caption); got != tc.want {
			t.Errorf("Parse(%q, %q)\n got  %+v\n want %+v", tc.name, tc.caption, got, tc.want)
		}
	}
}
