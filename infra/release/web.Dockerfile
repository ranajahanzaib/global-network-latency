FROM node:22-bookworm-slim
WORKDIR /app
RUN corepack enable && corepack prepare pnpm@10.6.3 --activate
COPY packages/contracts ./packages/contracts
RUN cd packages/contracts && pnpm install --frozen-lockfile --prod
COPY web ./web
RUN cd web && pnpm install --frozen-lockfile && pnpm build \
    && chown -R node:node /app
USER node
WORKDIR /app/web
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1
EXPOSE 3000
CMD ["pnpm", "start", "--hostname", "0.0.0.0"]
