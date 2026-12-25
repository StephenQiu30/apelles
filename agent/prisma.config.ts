import {defineConfig} from 'prisma/config';

const databaseUrl =
  process.env.AGENT_DATABASE_URL?.trim() ||
  'postgres://apelles:apelles-local@127.0.0.1:5432/apelles?schema=agent';

export default defineConfig({
  schema: 'prisma/schema.prisma',
  migrations: {
    path: 'prisma/migrations',
  },
  datasource: {
    url: databaseUrl,
  },
});
