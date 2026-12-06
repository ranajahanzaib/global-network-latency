# Contributing

Thank you for considering a contribution to the Global Internet Path Health Observatory.

## Before you begin

Review the documentation and open issues to understand the current project scope. For substantial changes, open an issue first so the approach and data requirements can be discussed. Do not include credentials, private probe information, or data that cannot be redistributed.

## Development

The dashboard is in `web/` and uses pnpm:

```sh
cd web
pnpm install --frozen-lockfile
pnpm dev
```

Use the package manager to update dependencies and commit the resulting lockfile. Keep changes focused and document any new environment variables in `.env.example`. Never commit real tokens, credentials, private keys, or local environment files. Keep the 5 GB raw archive limit and the source-specific data contracts intact.

## Pull requests

Pull requests should explain the problem, the approach, and any limitations. Include screenshots for visual changes and describe the checks run. Add or update tests when implementing behavior. Do not claim data ingestion, deployment, or analytical validation unless it has actually been performed.

## Community standards

Participation is governed by the [`Code of Conduct`](CODE_OF_CONDUCT.md). Bug reports and feature requests should include reproducible steps, expected behavior, and relevant logs with sensitive values removed.
