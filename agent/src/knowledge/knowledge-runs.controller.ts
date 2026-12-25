import {
  Body,
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  Res,
  UseGuards,
} from '@nestjs/common';
import {obj, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {FastifyReply} from 'fastify';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {KnowledgeRunsService} from './knowledge-runs.service.js';

const knowledgeRunRequestSchema = obj({
  runId: str({minLength: 1, maxLength: 128}),
  prompt: str({minLength: 1, maxLength: 8192}),
  callbackUrl: str({minLength: 1, maxLength: 1024}),
  callbackToken: str({minLength: 1, maxLength: 512}),
});

@Controller('internal/knowledge-runs')
@UseGuards(ServiceTokenGuard)
export class KnowledgeRunsController {
  constructor(private readonly knowledgeRuns: KnowledgeRunsService) {}

  @Post()
  @HttpCode(HttpStatus.OK)
  async run(
    @Body(new PiSchemaValidationPipe(knowledgeRunRequestSchema))
    body: Static<typeof knowledgeRunRequestSchema>,
    @Res({passthrough: true}) reply: FastifyReply,
  ) {
    const disconnected = new AbortController();
    const onClose = () => disconnected.abort();
    reply.raw.once('close', onClose);
    if (reply.raw.destroyed) {
      disconnected.abort();
    }
    try {
      return await this.knowledgeRuns.run(body, disconnected.signal);
    } finally {
      reply.raw.off('close', onClose);
    }
  }
}
