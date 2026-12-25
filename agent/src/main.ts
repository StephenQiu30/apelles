import {NestFactory} from '@nestjs/core';
import type {NestFastifyApplication} from '@nestjs/platform-fastify';
import {AppModule} from './app.module.js';
import {createHttpAdapter} from './common/fastify/fastify.adapter.js';
import {agentConfig} from './core/config/agent.config.js';
import type {AgentConfig} from './core/config/agent.config.js';

const app = await NestFactory.create<NestFastifyApplication>(
  AppModule,
  createHttpAdapter(),
);
app.enableShutdownHooks(['SIGINT', 'SIGTERM']);
const {port, host} = app.get<AgentConfig>(agentConfig.KEY);
try {
  await app.listen(port, host);
} catch (error) {
  await app.close();
  throw error;
}
