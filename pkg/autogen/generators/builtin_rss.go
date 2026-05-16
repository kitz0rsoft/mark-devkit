/*
	Copyright © 2024-2025 Macaroni OS Linux
	See AUTHORS and LICENSE for the license details and contributors.
*/

package generators

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/macaroni-os/mark-devkit/pkg/helpers"
	"github.com/macaroni-os/mark-devkit/pkg/kit"
	"github.com/macaroni-os/mark-devkit/pkg/logger"
	"github.com/macaroni-os/mark-devkit/pkg/specs"

	"github.com/geaaru/rest-guard/pkg/guard"
	guard_specs "github.com/geaaru/rest-guard/pkg/specs"
)

// Default artifact patterns for RSS feeds (source archives only)
var defaultArtifactPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\.tar\.(xz|gz|bz2|zst)$`),
}

// Date versions are bare 8+ digit strings; classify before semantic parsing.
var dateVersionPattern = regexp.MustCompile(`^\d{8,}$`)

// Default exclude patterns for RSS feeds (binaries, docs, etc.)
var defaultExcludePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)-w32-`),
	regexp.MustCompile(`(?i)-win`),
	regexp.MustCompile(`(?i)-linux-`),
	regexp.MustCompile(`(?i)-git-hourly`),
	regexp.MustCompile(`(?i)-git-daily`),
	regexp.MustCompile(`(?i)-snapshot`),
	regexp.MustCompile(`(?i)-dev`),
	regexp.MustCompile(`(?i)-rc[0-9]`),
	regexp.MustCompile(`(?i)\.txt$`),
	regexp.MustCompile(`(?i)\.sha[256]$`),
	regexp.MustCompile(`(?i)\.sig$`),
	regexp.MustCompile(`(?i)\.asc$`),
	regexp.MustCompile(`(?i)\.md5$`),
}

// RSSItem represents a parsed RSS/Atom feed entry with extracted metadata
type RSSItem struct {
	Title        string          `xml:"title"`
	Link         string          `xml:"link"`
	Guid         string          `xml:"guid"`
	MediaContent MediaContentXml `xml:"content"`
	Updated      string          `xml:"http://www.w3.org/2005/Atom updated"`
	ExtraInfo    string          `xml:"https://sourceforge.net/api/files.rdf# extra-info"`
	Sourceforge  bool            `xml:"https://sourceforge.net/api/sfelements.rdf# element"`
}

// RssFeed represents a parsed RSS 2.0 feed
type RssFeed struct {
	XMLName xml.Name  `xml:"rss"`
	Items   []RSSItem `xml:"channel>item"`
}

// AtomFeed represents a parsed Atom feed
type AtomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Entries []AtomEntry `xml:"http://www.w3.org/2005/Atom entry"`
}

// AtomEntry represents an Atom feed entry
type AtomEntry struct {
	Title   string     `xml:"title"`
	Links   []AtomLink `xml:"link"`
	Updated string     `xml:"updated"`
}

// AtomLink represents an Atom link element
type AtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
}

// SourceforgeRssFeed represents a SourceForge-specific RSS feed with extra metadata
type SourceforgeRssFeed struct {
	XMLName xml.Name `xml:"http://www.w3.org/1999/02/22-rdf-syntax-ns# RDF"`
	Items   []SFItem `xml:"item"`
}

// SFItem represents a SourceForge RSS feed item with extra info
type SFItem struct {
	Title        string          `xml:"title"`
	Link         string          `xml:"link"`
	Guid         string          `xml:"guid"`
	ExtraInfo    string          `xml:"https://sourceforge.net/api/files.rdf# extra-info"`
	MediaContent MediaContentXml `xml:"content"`
}

// MediaContentXml represents media:content element
type MediaContentXml struct {
	URL      string `xml:"url,attr"`
	Hash     string `xml:"hash,attr"`
	Filesize string `xml:"filesize,attr"`
}

// RssGenerator handles version and artifact enumeration from RSS/Atom feeds
type RssGenerator struct {
	*BaseGenerator
	RestGuard    *guard.RestGuard
	MapServices  map[string]*guard_specs.RestService
	RateLimit    string
	RateDuration string
}

// NewRssGenerator creates a new RssGenerator instance
func NewRssGenerator(opts map[string]string) *RssGenerator {
	log := logger.GetDefaultLogger()
	rg, _ := guard.NewRestGuard(log.Config.GetRest())

	// Override the default check redirect
	rg.Client.CheckRedirect = kit.CheckRedirect
	ans := &RssGenerator{
		BaseGenerator: NewBaseGenerator(opts),
		RestGuard:     rg,
	}

	// Set storage
	storage := *log.Config.GetStorage()
	mServicesI, ok := storage[specs.GeneratorBuiltinRss]
	if ok {
		ans.MapServices, _ = mServicesI.(map[string]*guard_specs.RestService)
	} else {
		// POST: storage is not initialized.
		ans.MapServices = make(map[string]*guard_specs.RestService, 0)
		storage[specs.GeneratorBuiltinRss] = ans.MapServices
	}

	if limit, present := opts[guard_specs.ServiceRateLimiter]; present {
		log.DebugC(fmt.Sprintf(
			":brain: Using rate limit %s...", limit))
		ans.RateLimit = limit
	}

	if limitDuration, present := opts["limit_duration"]; present {
		log.DebugC(fmt.Sprintf(
			":brain: Using rate duration %s...", limitDuration))
		ans.RateDuration = limitDuration
	}

	return ans
}

// GetRestGuardService retrieves or creates a RestService for rate limiting
func (g *RssGenerator) GetRestGuardService(service string) *guard_specs.RestService {
	var ans *guard_specs.RestService = nil
	if s, present := g.MapServices[service]; present {
		ans = s.Clone()
		// Ensure same rate limiter
		ans.RateLimiter = s.RateLimiter
	} else {
		log := logger.GetDefaultLogger()
		ans = guard_specs.NewRestService(service)
		ans.Retries = 3
		ans.SetOption(guard_specs.ServiceRateLimiter, g.RateLimit)
		if g.RateDuration != "" {
			duration, err := time.ParseDuration(g.RateDuration)
			if err != nil {
				log.DebugC(fmt.Sprintf(
					":brain:[%s] Error on processing duration %s: %s", service,
					g.RateDuration, err.Error()))
				ans.SetRateLimiter()
			} else {
				ans.SetRateLimiterWithDuration(duration)
			}
		} else {
			ans.SetRateLimiter()
		}
	}

	return ans
}

// GetType returns the generator type string
func (g *RssGenerator) GetType() string {
	return specs.GeneratorBuiltinRss
}

// parseVersionKey creates a sort key for version strings.
// Returns a tuple-like struct for sorting.
type versionKey struct {
	Kind  int    // 0=semantic, 1=date, 2=string
	Parts []int  // For semantic versions
	Date  string // For date versions
	Str   string // Fallback
}

func parseVersionKey(v string) versionKey {
	// Strip common prerelease suffixes before parsing: -rc1, -beta, -dev, -alpha, -snapshot, -git-hourly, -daily, etc.
	// This ensures 1.2.3-rc1 sorts as semantic (after 1.2.2, before 1.2.4) not as string
	prereleaseSuffixes := []string{
		"-rc", "-rc[0-9]",
		"-beta", "-beta[0-9]",
		"-alpha", "-alpha[0-9]",
		"-dev", "-snapshot",
		"-git-hourly", "-git-daily",
	}
	stripped := v
	for _, suffix := range prereleaseSuffixes {
		if strings.Contains(stripped, suffix) {
			stripped = strings.Split(stripped, suffix)[0]
			break
		}
	}

	// Check date-based FIRST (before numeric check) since a single 8+ digit number
	// like "202305151234" would otherwise be classified as semantic
	if dateVersionPattern.MatchString(stripped) {
		return versionKey{Kind: 1, Date: stripped}
	}

	parts := strings.Split(stripped, ".")

	// Try semantic (all numeric parts)
	var nums []int
	allNumeric := true
	for _, p := range parts {
		n := 0
		fmt.Sscanf(p, "%d", &n)
		if p != fmt.Sprintf("%d", n) && p != "" {
			allNumeric = false
		}
		nums = append(nums, n)
	}
	if allNumeric && len(parts) > 0 {
		return versionKey{Kind: 0, Parts: nums}
	}

	// Fallback to string sort
	return versionKey{Kind: 2, Str: v}
}

// compareVersionKeys compares two version keys for sorting
func compareVersionKeys(a, b versionKey) int {
	if a.Kind != b.Kind {
		return a.Kind - b.Kind
	}

	switch a.Kind {
	case 0: // Semantic
		for i := 0; i < len(a.Parts) && i < len(b.Parts); i++ {
			if a.Parts[i] != b.Parts[i] {
				return a.Parts[i] - b.Parts[i]
			}
		}
		return len(a.Parts) - len(b.Parts)
	case 1: // Date
		if a.Date < b.Date {
			return -1
		} else if a.Date > b.Date {
			return 1
		}
		return 0
	default: // String
		if a.Str < b.Str {
			return -1
		} else if a.Str > b.Str {
			return 1
		}
		return 0
	}
}

// fetchRssFeed fetches and parses an RSS/Atom feed, returning items
func (g *RssGenerator) fetchRssFeed(feedUrl string) ([]RSSItem, error) {
	uri, err := url.Parse(feedUrl)
	if err != nil {
		return nil, fmt.Errorf("[%s] invalid RSS URL: %w", "rss", err)
	}

	ssl := uri.Scheme == "https"

	// Use rest-guard for the request
	var node guard_specs.RestNode
	resource := ""
	if !strings.HasSuffix(feedUrl, "/") {
		resource = path.Base(uri.Path)
	}

	// Get the service for rate limiting
	service := g.GetRestGuardService(uri.Host)

	// Add node for this host
	node = *guard_specs.NewRestNode(uri.Host, uri.Host+path.Dir(uri.Path), ssl)
	service.AddNode(&node)

	t := service.GetTicket()
	defer t.Rip()

	_, err = g.RestGuard.CreateRequest(t, "GET", "/"+resource)
	if err != nil {
		return nil, fmt.Errorf("[%s] error creating request: %w", "rss", err)
	}

	err = g.RestGuard.Do(t)
	if err != nil {
		if t.Response != nil {
			return nil, fmt.Errorf("[%s] %s - %s - %s", "rss", uri.Path, err.Error(), t.Response.Status)
		} else {
			return nil, fmt.Errorf("[%s] %s - %s", "rss", uri.Path, err.Error())
		}
	}

	if t.Response.Body == nil {
		return nil, fmt.Errorf("[%s] Received invalid response body", "rss")
	}

	// Parse the response body
	items, err := parseXmlFeed(t.Response.Body)
	if err != nil {
		return nil, fmt.Errorf("[%s] failed to parse feed: %w", "rss", err)
	}

	return items, nil
}

// parseXmlFeed parses an XML response body as either RSS 2.0 or Atom
func parseXmlFeed(body interface{}) ([]RSSItem, error) {
	// The body from rest-guard is an io.ReadCloser, we need to read it first
	reader, ok := body.(interface{ Read([]byte) (int, error) })
	if !ok {
		return nil, fmt.Errorf("[%s] unexpected body type %T", "rss", body)
	}

	// Read the body
	if rc, ok := body.(interface{ Close() error }); ok {
		defer rc.Close()
	}

	// Read all content
	content := &strings.Builder{}
	if _, err := io.Copy(content, reader.(io.Reader)); err != nil {
		return nil, fmt.Errorf("[%s] error reading body: %w", "rss", err)
	}

	xmlData := content.String()

	// Try to detect feed type and parse accordingly
	// RSS 2.0: <rss> or <rss version=...>
	// Atom: <feed xmlns="http://www.w3.org/2005/Atom">
	// SourceForge RDF: <rdf:RDF xmlns:rdf=...>

	var items []RSSItem

	// Try RSS 2.0
	var rssFeed RssFeed
	if err := xml.Unmarshal([]byte(xmlData), &rssFeed); err == nil && len(rssFeed.Items) > 0 {
		items = make([]RSSItem, len(rssFeed.Items))
		for i, item := range rssFeed.Items {
			items[i] = item
		}
		return items, nil
	}

	// Try Atom
	var atomFeed AtomFeed
	if err := xml.Unmarshal([]byte(xmlData), &atomFeed); err == nil && len(atomFeed.Entries) > 0 {
		items = make([]RSSItem, len(atomFeed.Entries))
		for i, entry := range atomFeed.Entries {
			items[i] = RSSItem{
				Title:   entry.Title,
				Updated: entry.Updated,
			}
			for _, link := range entry.Links {
				if link.Rel == "alternate" || link.Rel == "" {
					items[i].Link = link.Href
					break
				}
			}
			// If no alternate link, use first link
			if items[i].Link == "" && len(entry.Links) > 0 {
				items[i].Link = entry.Links[0].Href
			}
		}
		return items, nil
	}

	// Try SourceForge RDF
	var sfFeed SourceforgeRssFeed
	if err := xml.Unmarshal([]byte(xmlData), &sfFeed); err == nil && len(sfFeed.Items) > 0 {
		items = make([]RSSItem, len(sfFeed.Items))
		for i, item := range sfFeed.Items {
			items[i] = RSSItem{
				Title:        item.Title,
				Link:         item.Link,
				Guid:         item.Guid,
				MediaContent: item.MediaContent,
			}
		}
		return items, nil
	}

	return nil, fmt.Errorf("[%s] could not parse feed as RSS, Atom, or SourceForge RDF", "rss")
}

// extractVersionFromTitle extracts a version string from a title using a regex matcher
func extractVersionFromTitle(title, matcher string) string {
	if matcher == "" {
		// Try to extract version from filename pattern
		// Look for version-like patterns: X.Y.Z, X.Y.Z-date, YYYYMMDD
		basename := title
		if strings.Contains(title, "/") {
			parts := strings.Split(title, "/")
			basename = parts[len(parts)-1]
		}
		re := regexp.MustCompile(`[-_](\d+(?:\.\d+)*)`)
		match := re.FindStringSubmatch(basename)
		if len(match) > 1 {
			return match[1]
		}
		return ""
	}

	re := regexp.MustCompile(matcher)
	match := re.FindStringSubmatch(title)
	if len(match) > 1 {
		raw := match[1]
		// If capture includes path separator, take only the version portion
		if strings.Contains(raw, "/") {
			parts := strings.Split(raw, "/")
			return parts[0]
		}
		return raw
	}
	return ""
}

// isDesiredArtifact checks if an artifact matches the desired patterns and is not excluded
func isDesiredArtifact(title string, artifactPatterns []*regexp.Regexp, excludePatterns []*regexp.Regexp) bool {
	basename := title
	if strings.Contains(title, "/") {
		parts := strings.Split(title, "/")
		basename = parts[len(parts)-1]
	}

	// Check exclusions on FULL title (path-level patterns appear in path)
	for _, pat := range excludePatterns {
		if pat.MatchString(title) {
			return false
		}
	}

	// Check inclusions on basename
	if len(artifactPatterns) > 0 {
		for _, pat := range artifactPatterns {
			if pat.MatchString(basename) {
				return true
			}
		}
		return false
	}

	// No inclusion patterns = accept all non-excluded
	return true
}

// rssFeedItem represents an item from an RSS feed after parsing
type rssFeedItem struct {
	Title    string
	Download string
	Version  string
	Size     int64
	MD5      string
	Updated  string
}

// fetchAndParseRss fetches an RSS feed and parses it into structured items
func (g *RssGenerator) fetchAndParseRss(feedUrl string) ([]rssFeedItem, error) {
	log := logger.GetDefaultLogger()

	// Fetch the feed
	itemsRaw, err := g.fetchRssFeed(feedUrl)
	if err != nil {
		return nil, err
	}

	// Parse items into rssFeedItem structs
	var items []rssFeedItem
	for _, item := range itemsRaw {
		f := rssFeedItem{
			Title:    item.Title,
			Download: item.Link,
			Size:     0,
			MD5:      "",
			Updated:  item.Updated,
		}

		// Prefer media:content's direct download URL and metadata when present.
		if item.MediaContent.URL != "" {
			f.Download = item.MediaContent.URL
		} else if item.Guid != "" && f.Download == "" {
			f.Download = item.Guid
		}

		if item.MediaContent.Filesize != "" {
			fmt.Sscanf(item.MediaContent.Filesize, "%d", &f.Size)
		}

		if item.MediaContent.Hash != "" {
			f.MD5 = item.MediaContent.Hash
		}

		items = append(items, f)
	}

	log.DebugC(fmt.Sprintf("[rss] Fetched %d items from %s", len(items), feedUrl))
	return items, nil
}

// sortVersions sorts a version slice in ascending or descending order
func sortVersions(versions []string, direction string) {
	sort.SliceStable(versions, func(i, j int) bool {
		cmp := compareVersionKeys(parseVersionKey(versions[i]), parseVersionKey(versions[j]))
		if direction == "oldest" {
			return cmp < 0
		}
		return cmp > 0
	})
}

// processVars copies atom variables before binding pn for template rendering.
func processVars(atom *specs.AutogenAtom) map[string]interface{} {
	vars := make(map[string]interface{}, len(atom.Vars)+1)
	for k, v := range atom.Vars {
		vars[k] = v
	}
	vars["pn"] = atom.Name
	return vars
}

// Process fetches the RSS feed, extracts versions and artifacts
func (g *RssGenerator) Process(atom *specs.AutogenAtom) (*map[string]interface{}, error) {
	log := logger.GetDefaultLogger()
	ans := make(map[string]interface{}, 0)

	if atom.Rss == nil || atom.Rss.Url == "" {
		return nil, fmt.Errorf("[%s] No RSS URL defined!", atom.Name)
	}
	if atom.Rss.Matcher == "" {
		return nil, fmt.Errorf("[%s] No RSS matcher defined!", atom.Name)
	}

	vars := processVars(atom)

	// Render the RSS URL with template variables
	rssUrl, err := helpers.RenderContentWithTemplates(
		atom.Rss.Url,
		"", "", "rss.url", vars, []string{},
	)
	if err != nil {
		return nil, fmt.Errorf("[%s] error on render rss.url: %w", atom.Name, err)
	}

	rssMatcher, err := helpers.RenderContentWithTemplates(
		atom.Rss.Matcher,
		"", "", "rss.matcher", vars, []string{},
	)
	if err != nil {
		return nil, fmt.Errorf("[%s] error on render rss.matcher: %w", atom.Name, err)
	}

	// Build artifact and exclude patterns
	artifactPatterns := defaultArtifactPatterns
	excludePatterns := defaultExcludePatterns

	if atom.Rss.Exclude != nil {
		// Build exclude patterns from string list
		excludePatterns = make([]*regexp.Regexp, 0, len(atom.Rss.Exclude)+len(defaultExcludePatterns))
		for _, pat := range atom.Rss.Exclude {
			re := regexp.MustCompile(pat)
			if re != nil {
				excludePatterns = append(excludePatterns, re)
			}
		}
		// Add defaults
		excludePatterns = append(excludePatterns, defaultExcludePatterns...)
	}

	log.DebugC(fmt.Sprintf(
		"[rss] Using RSS URL %s with matcher %s...", atom.Name, rssUrl))

	// Try mirrors in order
	var allItems []rssFeedItem
	feedUrls := []string{rssUrl}
	if atom.Rss.Mirrors != nil {
		for _, mirror := range atom.Rss.Mirrors {
			mirrorUrl, err := helpers.RenderContentWithTemplates(
				mirror, "", "", "rss.mirror", vars, []string{},
			)
			if err != nil {
				log.DebugC(fmt.Sprintf("[rss] Error rendering mirror URL %s: %s", mirror, err.Error()))
				continue
			}
			feedUrls = append(feedUrls, mirrorUrl)
		}
	}

	for i, feedUrl := range feedUrls {
		log.DebugC(fmt.Sprintf("[rss] Trying feed URL %d: %s", i+1, feedUrl))
		items, err := g.fetchAndParseRss(feedUrl)
		if err != nil {
			log.DebugC(fmt.Sprintf("[rss] Feed URL %s failed: %s, trying next mirror...", feedUrl, err.Error()))
			continue
		}
		if len(items) > 0 {
			allItems = items
			break
		}
	}

	if len(allItems) == 0 {
		return nil, fmt.Errorf("[%s] No items found in RSS feed after trying all mirrors", atom.Name)
	}

	// Extract versions from items
	versionSet := make(map[string][]rssFeedItem)
	for _, item := range allItems {
		ver := extractVersionFromTitle(item.Title, rssMatcher)
		if ver == "" {
			continue
		}
		if !isDesiredArtifact(item.Title, artifactPatterns, excludePatterns) {
			continue
		}
		versionSet[ver] = append(versionSet[ver], item)
	}

	if len(versionSet) == 0 {
		return nil, fmt.Errorf("[%s] No versions found in RSS feed with matcher %s", atom.Name, rssMatcher)
	}

	// Sort versions
	versions := make([]string, 0, len(versionSet))
	for ver := range versionSet {
		versions = append(versions, ver)
	}

	sortVersions(versions, atom.Rss.SortBy)

	// Build links map
	links := make(map[string]string, len(versionSet))
	for ver, items := range versionSet {
		if len(items) > 0 {
			links[ver] = items[0].Download
		}
	}

	ans["url"] = rssUrl
	ans["versions"] = versions
	ans["links"] = links

	log.DebugC(fmt.Sprintf("[rss] Found %d version(s) for %s: %v", len(versions), atom.Name, versions))

	return &ans, nil
}

// SetVersion builds artifacts for a specific version
func (g *RssGenerator) SetVersion(atom *specs.AutogenAtom, version string,
	mapref *map[string]interface{}) error {
	values := *mapref

	originalVersion, _ := values["original_version"].(string)
	rssMatcher, _ := values["rss_matcher"].(string)
	if rssMatcher == "" {
		rssMatcher = atom.Rss.Matcher
	}

	// Get the links and versions from process phase
	links, _ := values["links"].(map[string]string)
	versions, _ := values["versions"].([]string)

	if links == nil || versions == nil {
		return fmt.Errorf("[%s] RSS process phase did not complete, cannot set version", atom.Name)
	}

	// Check if the version exists — check version first, then fall back to originalVersion
	if _, ok := links[version]; !ok {
		if _, ok := links[originalVersion]; !ok {
			return fmt.Errorf("[%s] version %s not found in RSS feed", atom.Name, version)
		}
	}

	// Build artifacts from the links
	tarballName := atom.Tarball
	if tarballName == "" {
		tarballVersion := version
		tarballName = fmt.Sprintf("%s-%s.tar.gz", atom.Name, tarballVersion)
	} else {
		var err error
		tarballName, err = helpers.RenderContentWithTemplates(
			tarballName, "", "", "artefact.tarball", values, []string{},
		)
		if err != nil {
			return err
		}
	}

	// Build artifacts from atom.Assets or from the RSS links
	artefacts := []*specs.AutogenArtefact{}

	if atom.HasAssets() {
		// Use assets defined in the spec
		for _, asset := range atom.Assets {
			name, err := helpers.RenderContentWithTemplates(
				asset.Name, "", "", "asset.name", values, []string{},
			)
			if err != nil {
				return err
			}

			var srcUri string
			if asset.Prefix != "" {
				srcUri, err = helpers.RenderContentWithTemplates(
					asset.Prefix, "", "", "asset.prefix", values, []string{},
				)
				if err != nil {
					return err
				}
				if !strings.HasSuffix(srcUri, "/") {
					srcUri += "/"
				}
				srcUri += name
			} else {
				srcUri, err = helpers.RenderContentWithTemplates(
					asset.Url, "", "", "asset.url", values, []string{},
				)
				if err != nil {
					return err
				}
			}

			artefacts = append(artefacts, &specs.AutogenArtefact{
				SrcUri: []string{srcUri},
				Use:    asset.Use,
				Name:   name,
			})
		}
	} else if links != nil {
		// Use the RSS link for this version
		linkUrl, ok := links[originalVersion]
		if !ok {
			linkUrl, ok = links[version]
		}
		if ok {
			artefacts = append(artefacts, &specs.AutogenArtefact{
				SrcUri: []string{linkUrl},
				Name:   tarballName,
			})
		}
	}

	if len(artefacts) == 0 {
		// Fallback: create a basic artifact from the version
		linkUrl := links[version]
		if linkUrl == "" {
			linkUrl = links[originalVersion]
		}
		artefacts = append(artefacts, &specs.AutogenArtefact{
			SrcUri: []string{linkUrl},
			Name:   tarballName,
		})
	}

	values["artefacts"] = artefacts
	delete(values, "versions")
	delete(values, "links")

	return nil
}
