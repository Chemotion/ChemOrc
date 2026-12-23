package api

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// HelpLinks are where the dashboard's Help page leads.
type HelpLinks struct {
	GettingStarted string `json:"gettingStarted"`
	ChemOrcDocs    string `json:"chemOrcDocs"`
	ElnDocs        string `json:"elnDocs"`
	Helpdesk       string `json:"helpdesk"`
}

func handleHelpLinks(c *marten.Ctx) error {
	return c.OK(HelpLinks{GettingStarted: core.GettingStartedURL, ChemOrcDocs: core.DocsSiteURL, ElnDocs: core.ElnDocsURL, Helpdesk: core.HelpdeskURL})
}
