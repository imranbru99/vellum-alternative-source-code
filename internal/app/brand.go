// Package app contains the product modules.
package app

import "github.com/imranbru99/vellum-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Proofmark", Tagline: "Test every prompt before your customers do",
	Description: "Proofmark is a self-hosted platform for building with language models. Version prompts, compare them side by side, run test suites, release to staging and production, and monitor every call.",
	Repo:        "https://github.com/imranbru99/vellum-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "layers", Title: "Prompt versions", Text: "Every save is a numbered version with its model, settings and author. Compare any two line by line."},
		{Icon: "check", Title: "Test suites", Text: "Keep the cases that matter and check each answer for text, patterns, valid JSON or length. The pass rate is recorded per version."},
		{Icon: "shield", Title: "Release gates", Text: "Set a minimum pass rate. A version that has not reached it cannot go to production."},
		{Icon: "play", Title: "Side-by-side comparison", Text: "Send the same inputs to up to three versions and read the answers, time and cost next to each other."},
		{Icon: "bolt", Title: "Workflows", Text: "Chain prompts, text templates and stop conditions. Call the whole chain with one request."},
		{Icon: "chart", Title: "Monitoring", Text: "Each call keeps its inputs, output, tokens, time, cost and rating. Turn a bad answer into a test case with one button."},
	},
	FAQ: []platform.QA{
		{Q: "Which models can I use?", A: "Any endpoint that follows the OpenAI chat completions format, including OpenRouter, Groq, vLLM and Ollama."},
		{Q: "What is a mock model?", A: "A model that returns fixed text with your inputs filled in. It lets you test the interface, workflows and API without spending anything."},
		{Q: "How do I change a live prompt?", A: "Release another version. Your software keeps calling the same address, so there is nothing to deploy on your side."},
		{Q: "Can I go back?", A: "Yes. Release the earlier version again. The release history shows who changed what and when."},
		{Q: "Is Proofmark the same as Vellum?", A: "No. It is an independent project with its own code and has no connection to the company behind Vellum."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Draft", Blurb: "For one developer.", Limits: map[string]int64{"calls": 500, "seats": 2, "prompts": 5, "workflows": 1}, Perks: []string{"500 calls a month", "5 prompts", "1 workflow", "2 seats"}},
		{Key: "team", Name: "Edition", Blurb: "For a product team.", Price: 4900, Limits: map[string]int64{"calls": 50000, "seats": 15, "prompts": 100, "workflows": 25}, Perks: []string{"50,000 calls a month", "100 prompts", "25 workflows", "15 seats"}},
		{Key: "scale", Name: "Press", Blurb: "For many products and teams.", Price: 19900, Limits: map[string]int64{"calls": -1, "seats": -1, "prompts": -1, "workflows": -1}, Perks: []string{"Unlimited calls", "Unlimited prompts", "Unlimited workflows", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/prompts", Label: "Prompts", Icon: "file", Min: "viewer"}, {Href: "/app/compare", Label: "Compare", Icon: "layers", Min: "editor"}, {Href: "/app/suites", Label: "Test suites", Icon: "check", Min: "viewer"}, {Href: "/app/cases", Label: "Test cases", Icon: "list", Min: "viewer"},
		{Href: "/app/workflows", Label: "Workflows", Icon: "bolt", Min: "viewer"}, {Href: "/app/calls", Label: "Calls", Icon: "chart", Min: "viewer"}, {Href: "/app/models", Label: "Models", Icon: "cpu", Min: "manager"},
	},
	Metrics: map[string]string{"calls": "calls"},
	Post: platform.Post{Title: "Change one word, test everything", Summary: "Prompts deserve the care you give to code.",
		Body: "A prompt looks like a note, so people edit it like one. They improve an answer for one customer and spoil it for three others without noticing.\n\nCollect the cases that went wrong before. Ten real ones are worth more than a hundred invented ones. Write down what a good answer must contain and what it must never say. Run all of them after each change, however small.\n\nIn Proofmark a release gate stops a version that has not reached its pass rate. That rule feels strict exactly until the first time it saves you."},
	About:     []string{"A prompt is a piece of your product, yet it is often edited in place with no history and no tests. Proofmark gives it both.", "The path is always the same: save a version, run the suite, release it, watch the calls."},
	DocsIntro: "Call released prompts and workflows from your own software, rate answers and manage your prompts and data.",
}
