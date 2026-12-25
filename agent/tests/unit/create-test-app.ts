import {fauxProvider} from '@earendil-works/pi-ai';
import type {FauxProviderHandle} from '@earendil-works/pi-ai';
import type {NestFastifyApplication} from '@nestjs/platform-fastify';
import {Test} from '@nestjs/testing';
import {PrismaPg} from '@prisma/adapter-pg';
import pg from 'pg';
import {AppModule} from '#agent/app.module';
import {createHttpAdapter} from '#agent/common/fastify/fastify.adapter';
import {
  agentConfig,
  defaultDatabaseUrl,
  loadConfig,
} from '#agent/core/config/agent.config';
import {PrismaClient} from '#agent/generated/prisma/client';
import {ModelsService} from '#agent/pi/models.service';
import {resolvePgSchema} from '#agent/prisma/prisma.service';

export interface TestAppHandle {
  readonly app: NestFastifyApplication;
  readonly faux: FauxProviderHandle;
  close(): Promise<void>;
}

/** Truncates all tables inside the `agent` PostgreSQL schema for clean isolated tests. */
export async function resetAgentSchema(
  databaseUrl = process.env.AGENT_DATABASE_URL?.trim() || defaultDatabaseUrl,
): Promise<void> {
  const schema = resolvePgSchema(databaseUrl);
  const pool = new pg.Pool({connectionString: databaseUrl, max: 2});
  const adapter = new PrismaPg(pool, {schema});
  const prisma = new PrismaClient({adapter});
  await prisma.$connect();
  await prisma.$transaction([
    prisma.agentRunSkillPin.deleteMany(),
    prisma.agentSkillFile.deleteMany(),
    prisma.agentSkillVersion.deleteMany(),
    prisma.agentSkill.deleteMany(),
    prisma.agentMcpServer.deleteMany(),
    prisma.agentMemory.deleteMany(),
    prisma.durableDocumentRevision.deleteMany(),
    prisma.durableDocument.deleteMany(),
    prisma.durableSubmission.deleteMany(),
    prisma.durableTask.deleteMany(),
    prisma.durableEntry.deleteMany(),
    prisma.agentConversationMeta.deleteMany(),
    prisma.durableConversation.deleteMany(),
    prisma.durableRecordId.deleteMany(),
    prisma.durableMetadata.deleteMany(),
  ]);
  await prisma.$disconnect();
  await pool.end();
}

/**
 * Boots the real NestJS + Fastify + Prisma + Pi Durable `AppModule` against the
 * live local PostgreSQL `agent` schema, substituting only the LLM provider with
 * `@earendil-works/pi-ai`'s official `fauxProvider()`.
 */
export async function createTestApp(
  env: NodeJS.ProcessEnv = {},
  options: {readonly withFauxModel?: boolean; readonly cleanDb?: boolean} = {},
): Promise<TestAppHandle> {
  const databaseUrl =
    env.AGENT_DATABASE_URL?.trim() ||
    process.env.AGENT_DATABASE_URL?.trim() ||
    defaultDatabaseUrl;

  if (options.cleanDb !== false) {
    await resetAgentSchema(databaseUrl);
  }

  const config = loadConfig({
    AGENT_SERVICE_TOKEN: 'test-service-token',
    AGENT_DATABASE_URL: databaseUrl,
    ...env,
  });

  const faux = fauxProvider({
    provider: 'faux-test',
    models: [{id: 'faux-model', reasoning: true}],
    tokensPerSecond: 10_000,
  });

  const moduleRef = await Test.createTestingModule({
    imports: [AppModule],
  })
    .overrideProvider(agentConfig.KEY)
    .useValue(config)
    .compile();

  const modelsService = moduleRef.get(ModelsService);
  if (options.withFauxModel !== false) {
    modelsService.setProvider(faux.provider);
    modelsService.setDefaultModel({
      provider: 'faux-test',
      modelId: 'faux-model',
    });
  }

  const app =
    moduleRef.createNestApplication<NestFastifyApplication>(
      createHttpAdapter(),
    );
  await app.init();
  await app.getHttpAdapter().getInstance().ready();

  return {
    app,
    faux,
    close: () => app.close(),
  };
}
