<p align="center"><img src="web/static/icon.svg" width="72" alt="Proofmark logo"></p>
<h1 align="center">Proofmark: Vellum AI alternative in Go</h1>
<p align="center">A self-hosted prompt management and LLM evaluation platform: version prompts, test them, release them and monitor every call.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![Prompt editor with versions, trial run and release controls](docs/screenshots/prompt.jpg)

## What it does

A prompt is part of your product. Proofmark gives it versions, tests and a release process, and your software always calls one address.

- **Prompt versions** with model, temperature, answer limit, author and note, plus a line-by-line comparison
- **Test suites** with six checks: contains, does not contain, equals, matches a pattern, valid JSON and maximum length
- **Release gates**: set a pass rate, and a version that has not reached it cannot go to production
- **Staging and production** releases with full history; go back by releasing an earlier version
- **Side-by-side comparison** of up to three versions with the same inputs
- **Workflows** that chain prompts, text templates and stop conditions behind one API call
- **Monitoring**: inputs, output, tokens, time, cost and rating for each call, with search and filters
- **From call to test**: turn a bad answer into a test case with one button
- **Models**: any OpenAI-compatible endpoint, or mock models that cost nothing

Workflows run their steps in order. There is no drag-and-drop canvas, and tests compare text by rule rather than by a second model.

## Screenshots

| Overview | Test suite |
| --- | --- |
| ![Overview](docs/screenshots/dashboard.jpg) | ![Test suite](docs/screenshots/suite.jpg) |

| Evaluation | Workflow |
| --- | --- |
| ![Evaluation results](docs/screenshots/evaluation.jpg) | ![Workflow steps](docs/screenshots/workflow.jpg) |

| Public site | Calls |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Call monitoring](docs/screenshots/calls.jpg) |

<p align="center"><img src="docs/screenshots/mobile.jpg" width="260" alt="Overview on a phone"></p>

## API example

Call the released version of a prompt, then rate the answer:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/prompts/support-reply/execute \
  -H "Authorization: Bearer $API_KEY" \
  -d '{"inputs": {"customer": "Rana", "message": "Where is my parcel?"}}'

curl -X POST http://127.0.0.1:8080/api/v1/calls/12/rating \
  -H "Authorization: Bearer $API_KEY" -d '{"rating": "good"}'
```

Workflows use `POST /api/v1/workflows/{name}/execute` in the same way.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications and evaluation progress over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, all modules |
| Editor | Create and change records, start work |
| Viewer | Read and export |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/vellum-alternative-source-code.git
cd vellum-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Owners and managers add models under **Models**: any endpoint that follows the OpenAI chat completions format (OpenAI, OpenRouter, Groq, vLLM, Ollama and others), with its key and price. Keys are encrypted at rest and never shown again. A **mock model** returns fixed text with your inputs filled in, so prompts, workflows and the API can be tried without an account. The demo uses mock models only.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

## Notice

Proofmark is an independent project with its own code and design. It is not affiliated with, endorsed by or derived from Vellum or the company behind it. That name is used only to describe the kind of software this is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
