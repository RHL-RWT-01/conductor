# Engineering Factory Dashboard

Separately deployable **Next.js 15 + TypeScript + Tailwind CSS v4** operational control plane for Engineering Factory.

Design system tokens (`Dark Mode OLED`, `IBM Plex Sans` + `JetBrains Mono`) live in [../../design-system/engineering-factory/MASTER.md](../../design-system/engineering-factory/MASTER.md).

## Local Development

```bash
cd apps/dashboard
npm install
cp .env.example .env.local
npm run dev
```

Open [http://localhost:3000](http://localhost:3000). By default, Next.js proxies `/api/factory/*` server-side to `FACTORY_API_INTERNAL_URL` (`http://localhost:8080`).

## Standalone Production Build & Docker Deployment

`next.config.ts` enables `output: "standalone"`, so the dashboard deploys independently of the Go control plane:

```bash
# Build locally
npm run typecheck
npm run build
npm run start

# Or build & run as a standalone container
docker build \
  --build-arg FACTORY_API_INTERNAL_URL=http://factory-api:8080 \
  -t engineering-factory-dashboard:latest .
docker run -p 3000:3000 engineering-factory-dashboard:latest
```
