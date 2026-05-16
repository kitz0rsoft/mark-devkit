/*
Copyright © 2024-2025 Macaroni OS Linux
See AUTHORS and LICENSE for the license details and contributors.
*/
package generators

import (
	"regexp"
	"strings"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/macaroni-os/mark-devkit/pkg/specs"
)

func TestRssGenerator(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "RSS Generator Suite")
}

var _ = Describe("RSS Generator", func() {

	Describe("parseVersionKey", func() {
		It("should parse semantic versions as numeric", func() {
			key := parseVersionKey("1.2.3")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{1, 2, 3}))
		})

		It("should parse semantic versions with prerelease suffixes as numeric", func() {
			key := parseVersionKey("1.2.3-rc1")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{1, 2, 3}))
		})

		It("should parse semantic versions with beta suffix as numeric", func() {
			key := parseVersionKey("2.0.0-beta")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{2, 0, 0}))
		})

		It("should parse semantic versions with alpha suffix as numeric", func() {
			key := parseVersionKey("0.1.0-alpha.1")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{0, 1, 0}))
		})

		It("should parse semantic versions with dev suffix as numeric", func() {
			key := parseVersionKey("1.0.0-dev")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{1, 0, 0}))
		})

		It("should parse semantic versions with snapshot suffix as numeric", func() {
			key := parseVersionKey("3.0.0-snapshot")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{3, 0, 0}))
		})

		It("should parse semantic versions with git-hourly suffix as numeric", func() {
			key := parseVersionKey("1.0.0-git-hourly")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{1, 0, 0}))
		})

		It("should parse date-based versions as date type", func() {
			key := parseVersionKey("20221026")
			Expect(key.Kind).To(Equal(1))
			Expect(key.Date).To(Equal("20221026"))
		})

		It("should parse date-based versions with 8+ digits as date type", func() {
			key := parseVersionKey("202305151234")
			Expect(key.Kind).To(Equal(1))
			Expect(key.Date).To(Equal("202305151234"))
		})

		It("should fall back to string sort for non-numeric versions", func() {
			key := parseVersionKey("custom-v1.2")
			Expect(key.Kind).To(Equal(2))
			Expect(key.Str).To(Equal("custom-v1.2"))
		})

		It("should fall back to string sort for single letter", func() {
			key := parseVersionKey("a")
			Expect(key.Kind).To(Equal(2))
			Expect(key.Str).To(Equal("a"))
		})

		It("should parse two-part semantic versions", func() {
			key := parseVersionKey("1.3")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{1, 3}))
		})

		It("should parse single numeric version", func() {
			key := parseVersionKey("5")
			Expect(key.Kind).To(Equal(0))
			Expect(key.Parts).To(Equal([]int{5}))
		})
	})

	Describe("compareVersionKeys", func() {
		It("should compare semantic versions correctly", func() {
			a := versionKey{Kind: 0, Parts: []int{1, 2, 3}}
			b := versionKey{Kind: 0, Parts: []int{1, 2, 4}}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should compare semantic versions with different major versions", func() {
			a := versionKey{Kind: 0, Parts: []int{2, 0, 0}}
			b := versionKey{Kind: 0, Parts: []int{1, 9, 9}}
			Expect(compareVersionKeys(a, b)).To(Equal(1))
		})

		It("should compare semantic versions with different part counts", func() {
			a := versionKey{Kind: 0, Parts: []int{1, 2}}
			b := versionKey{Kind: 0, Parts: []int{1, 2, 0}}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should compare date versions correctly", func() {
			a := versionKey{Kind: 1, Date: "20220101"}
			b := versionKey{Kind: 1, Date: "20230101"}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should compare string versions correctly", func() {
			a := versionKey{Kind: 2, Str: "alpha"}
			b := versionKey{Kind: 2, Str: "beta"}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should prefer semantic over date", func() {
			a := versionKey{Kind: 0, Parts: []int{1, 0, 0}}
			b := versionKey{Kind: 1, Date: "20230101"}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should prefer date over string", func() {
			a := versionKey{Kind: 1, Date: "20230101"}
			b := versionKey{Kind: 2, Str: "custom"}
			Expect(compareVersionKeys(a, b)).To(Equal(-1))
		})

		It("should return 0 for equal keys", func() {
			a := versionKey{Kind: 0, Parts: []int{1, 2, 3}}
			b := versionKey{Kind: 0, Parts: []int{1, 2, 3}}
			Expect(compareVersionKeys(a, b)).To(Equal(0))
		})
	})

	Describe("extractVersionFromTitle", func() {
		It("should extract version from filename with dash separator", func() {
			result := extractVersionFromTitle("package-1.2.3.tar.gz", "")
			Expect(result).To(Equal("1.2.3"))
		})

		It("should extract version from filename with underscore separator", func() {
			result := extractVersionFromTitle("package_1.2.3.tar.gz", "")
			Expect(result).To(Equal("1.2.3"))
		})

		It("should extract version from path", func() {
			result := extractVersionFromTitle("/path/to/package-1.2.3.tar.gz", "")
			Expect(result).To(Equal("1.2.3"))
		})

		It("should extract version with custom matcher", func() {
			result := extractVersionFromTitle("version-2.0.0-release", "version-(\\d+\\.\\d+\\.\\d+)")
			Expect(result).To(Equal("2.0.0"))
		})

		It("should return empty string when no version found", func() {
			result := extractVersionFromTitle("no-version-here.txt", "")
			Expect(result).To(Equal(""))
		})

		It("should extract version from date-stamped filename", func() {
			result := extractVersionFromTitle("package-20221026.tar.gz", "")
			Expect(result).To(Equal("20221026"))
		})
	})

	Describe("isDesiredArtifact", func() {
		It("should accept tarball files by default", func() {
			Expect(isDesiredArtifact("package-1.0.tar.gz", nil, nil)).To(BeTrue())
		})

		It("should accept bz2 files", func() {
			Expect(isDesiredArtifact("package-1.0.tar.bz2", nil, nil)).To(BeTrue())
		})

		It("should accept xz files", func() {
			Expect(isDesiredArtifact("package-1.0.tar.xz", nil, nil)).To(BeTrue())
		})

		It("should accept zst files", func() {
			Expect(isDesiredArtifact("package-1.0.tar.zst", nil, nil)).To(BeTrue())
		})

		It("should reject windows binaries", func() {
			Expect(isDesiredArtifact("package-1.0-win.exe", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject linux binaries", func() {
			Expect(isDesiredArtifact("package-1.0-linux-amd64.deb", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject git-hourly builds", func() {
			Expect(isDesiredArtifact("package-1.0-git-hourly.tar.gz", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject git-daily builds", func() {
			Expect(isDesiredArtifact("package-1.0-git-daily.tar.gz", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject snapshot builds", func() {
			Expect(isDesiredArtifact("package-1.0-snapshot.tar.gz", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject dev builds", func() {
			Expect(isDesiredArtifact("package-1.0-dev.tar.gz", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject rc builds", func() {
			Expect(isDesiredArtifact("package-1.0-rc1.tar.gz", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject text files", func() {
			Expect(isDesiredArtifact("package-1.0.txt", nil, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject checksum files", func() {
			Expect(isDesiredArtifact("package-1.0.sha256", defaultArtifactPatterns, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject signature files", func() {
			Expect(isDesiredArtifact("package-1.0.asc", defaultArtifactPatterns, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject md5 files", func() {
			Expect(isDesiredArtifact("package-1.0.md5", defaultArtifactPatterns, defaultExcludePatterns)).To(BeFalse())
		})

		It("should reject 32-bit Windows binaries", func() {
			Expect(isDesiredArtifact("package-1.0-w32.zip", defaultArtifactPatterns, defaultExcludePatterns)).To(BeFalse())
		})

		It("should accept tarball when custom patterns match", func() {
			patterns := []*regexp.Regexp{regexp.MustCompile(`(?i)\.tar\.gz$`)}
			Expect(isDesiredArtifact("package-1.0.tar.gz", patterns, nil)).To(BeTrue())
		})

		It("should reject tarball when custom patterns don't match", func() {
			patterns := []*regexp.Regexp{regexp.MustCompile(`(?i)\.zip$`)}
			Expect(isDesiredArtifact("package-1.0.tar.gz", patterns, nil)).To(BeFalse())
		})
	})

	Describe("sortVersions", func() {
		It("should sort semantic versions in descending order by default", func() {
			versions := []string{"1.0.0", "3.0.0", "2.0.0"}
			sortVersions(versions, "")
			Expect(versions).To(Equal([]string{"3.0.0", "2.0.0", "1.0.0"}))
		})

		It("should sort semantic versions in ascending order with 'oldest'", func() {
			versions := []string{"1.0.0", "3.0.0", "2.0.0"}
			sortVersions(versions, "oldest")
			Expect(versions).To(Equal([]string{"1.0.0", "2.0.0", "3.0.0"}))
		})

		It("should sort date versions in descending order", func() {
			versions := []string{"20220101", "20240101", "20230101"}
			sortVersions(versions, "")
			Expect(versions).To(Equal([]string{"20240101", "20230101", "20220101"}))
		})

		It("should sort date versions in ascending order with 'oldest'", func() {
			versions := []string{"20220101", "20240101", "20230101"}
			sortVersions(versions, "oldest")
			Expect(versions).To(Equal([]string{"20220101", "20230101", "20240101"}))
		})

		It("should sort versions with prerelease suffixes correctly", func() {
			versions := []string{"1.2.3-rc1", "1.2.2", "1.2.4"}
			sortVersions(versions, "")
			// 1.2.3-rc1 strips to 1.2.3, same as literal "1.2.3" - stable sort preserves order
			Expect(versions).To(Equal([]string{"1.2.4", "1.2.3-rc1", "1.2.2"}))
		})

		It("should handle empty version list", func() {
			versions := []string{}
			sortVersions(versions, "")
			Expect(versions).To(BeEmpty())
		})

		It("should handle single version", func() {
			versions := []string{"1.0.0"}
			sortVersions(versions, "")
			Expect(versions).To(Equal([]string{"1.0.0"}))
		})

		It("should use sort.SliceStable for deterministic ordering", func() {
			// Create versions that would have the same comparison result
			// Stable sort should preserve their relative order
			versions := []string{"1.0.0-rc1", "1.0.0-beta"}
			sortVersions(versions, "")
			// Both strip to 1.0.0, so stable sort preserves original order
			Expect(versions).To(Equal([]string{"1.0.0-rc1", "1.0.0-beta"}))
		})
	})

	Describe("SortStable property", func() {
		It("should preserve order for equal comparison results", func() {
			versions := []string{"3.0.0", "2.0.0", "1.0.0"}
			sortVersions(versions, "")
			Expect(versions).To(Equal([]string{"3.0.0", "2.0.0", "1.0.0"}))
		})
	})

	Describe("processVars", func() {
		It("should bind pn without mutating a nil vars map", func() {
			atom := &specs.AutogenAtom{Name: "package"}
			vars := processVars(atom)
			Expect(vars["pn"]).To(Equal("package"))
			Expect(atom.Vars).To(BeNil())
		})

		It("should copy existing variables", func() {
			atom := &specs.AutogenAtom{Name: "package", Vars: map[string]interface{}{"foo": "bar"}}
			vars := processVars(atom)
			Expect(vars["pn"]).To(Equal("package"))
			Expect(vars["foo"]).To(Equal("bar"))
			Expect(atom.Vars["pn"]).To(BeNil())
		})
	})

	Describe("parseXmlFeed", func() {
		It("should parse RSS 2.0 items", func() {
			body := strings.NewReader(`<rss version="2.0"><channel><item><title>package-1.2.3.tar.gz</title><link>https://example.test/package-1.2.3.tar.gz</link></item></channel></rss>`)
			items, err := parseXmlFeed(body)
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1))
			Expect(items[0].Title).To(Equal("package-1.2.3.tar.gz"))
			Expect(items[0].Link).To(Equal("https://example.test/package-1.2.3.tar.gz"))
		})

		It("should parse Atom entries", func() {
			body := strings.NewReader(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><title>package-2.0.0.tar.gz</title><link href="https://example.test/package-2.0.0.tar.gz" rel="alternate"/><updated>2026-01-01T00:00:00Z</updated></entry></feed>`)
			items, err := parseXmlFeed(body)
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1))
			Expect(items[0].Title).To(Equal("package-2.0.0.tar.gz"))
			Expect(items[0].Link).To(Equal("https://example.test/package-2.0.0.tar.gz"))
			Expect(items[0].Updated).To(Equal("2026-01-01T00:00:00Z"))
		})

		It("should parse SourceForge RDF media content", func() {
			body := strings.NewReader(`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:media="http://video.search.yahoo.com/mrss/"><item><title>package-3.0.0.tar.gz</title><link>https://example.test/package-3.0.0.tar.gz</link><media:content url="https://example.test/package-3.0.0.tar.gz" filesize="123" hash="abc"/></item></rdf:RDF>`)
			items, err := parseXmlFeed(body)
			Expect(err).NotTo(HaveOccurred())
			Expect(items).To(HaveLen(1))
			Expect(items[0].Title).To(Equal("package-3.0.0.tar.gz"))
			Expect(items[0].MediaContent.URL).To(Equal("https://example.test/package-3.0.0.tar.gz"))
			Expect(items[0].MediaContent.Filesize).To(Equal("123"))
			Expect(items[0].MediaContent.Hash).To(Equal("abc"))
		})

		It("should reject an unknown body type", func() {
			_, err := parseXmlFeed("not a reader")
			Expect(err).To(HaveOccurred())
		})
	})
})
