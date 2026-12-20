package main

// The links at the bottom of each page: what a link is, the checks it must pass,
// and the text suggested for one from its address.

import (
	"net/url"
	"strings"
)

// Link is one link at the bottom of each page, to any other site.
type Link struct {
	URL  string `json:"url,omitempty"`
	Text string `json:"text,omitempty"`
}

// The names of sites that groups often link to, by the end of the address's host.
var knownSites = map[string]string{
	"facebook.com": "Facebook", "instagram.com": "Instagram", "nextdoor.com": "Nextdoor",
	"youtube.com": "YouTube", "x.com": "X", "bsky.app": "Bluesky", "threads.com": "Threads",
	"tiktok.com": "TikTok", "linkedin.com": "LinkedIn", "meetup.com": "Meetup",
	"eventbrite.com": "Eventbrite", "discord.gg": "Discord", "discord.com": "Discord",
	"whatsapp.com": "WhatsApp", "groups.google.com": "Google Groups", "github.com": "GitHub",
}

// linkText suggests the text for a link from its address: a well-known site's
// name, or else the host name without "www.". It returns "" for an address it
// can't read.
func linkText(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for domain, name := range knownSites {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return name
		}
	}
	return strings.TrimPrefix(host, "www.")
}

// check checks one link: both its address and its text are needed.
func (l Link) check(k *checker) {
	if l.URL == "" {
		k.fail("url", "required")
	}
	k.link("url", l.URL)
	k.text("text", l.Text, maxShortText, required)
}
