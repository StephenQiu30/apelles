FROM node:24.19.0-alpine AS build
RUN corepack enable && corepack prepare pnpm@12.4.2 --activate
WORKDIR /app
COPY agent/package.json agent/pnpm-lock.yaml agent/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY agent/nest-cli.json agent/tsconfig*.json agent/prisma.config.ts ./
COPY agent/prisma ./prisma
COPY agent/src ./src
RUN pnpm build && pnpm prune --prod

FROM node:24.19.0-alpine
WORKDIR /app
ENV NODE_ENV=production AGENT_HOST=0.0.0.0
COPY --from=build /app/package.json ./
COPY --from=build /app/node_modules ./node_modules
COPY --from=build /app/prisma ./prisma
COPY --from=build /app/prisma.config.ts ./
COPY --from=build /app/dist ./dist
USER node
EXPOSE 3124
CMD ["node", "dist/main.js"]
