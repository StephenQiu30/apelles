import {fauxProvider} from '@earendil-works/pi-ai';
import type {FauxProviderHandle} from '@earendil-works/pi-ai';
import type {NestFastifyApplication} from '@nestjs/platform-fastify';
import {Test} from '@nestjs/testing';
import {AppModule} from '#agent/app.module';
import {createHttpAdapter} from '#agent/common/fastify/fastify.adapter';
import {agentConfig, loadConfig} from '#agent/core/config/agent.config';
import {ModelsService} from '#agent/pi/models.service';
import {PrismaService} from '#agent/prisma/prisma.service';

export interface TestAppHandle {
  readonly app: NestFastifyApplication;
  readonly faux: FauxProviderHandle;
  close(): Promise<void>;
}

/**
 * Boots the real NestJS + Fastify AppModule with Pi's official `fauxProvider()`.
 * In unit mode (`storageMode: 'memory'`), PrismaService is omitted so tests run
 * instantaneously without requiring database I/O.
 */
export async function createTestApp(
  env: NodeJS.ProcessEnv = {},
  options: {readonly withFauxModel?: boolean} = {},
): Promise<TestAppHandle> {
  const storageMode = env.AGENT_STORAGE_MODE?.trim() || 'memory';
  const config = loadConfig({
    AGENT_SERVICE_TOKEN: 'test-service-token',
    AGENT_STORAGE_MODE: storageMode,
    ...env,
  });

  const faux = fauxProvider({
    provider: 'faux-test',
    models: [{id: 'faux-model', reasoning: true}],
    tokensPerSecond: 10_000,
  });

  const builder = Test.createTestingModule({
    imports: [AppModule],
  })
    .overrideProvider(agentConfig.KEY)
    .useValue(config);

  if (storageMode === 'memory') {
    builder.overrideProvider(PrismaService).useValue(undefined);
  }

  const moduleRef = await builder.compile();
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
