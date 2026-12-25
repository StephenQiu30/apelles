import {
  Controller,
  HttpCode,
  HttpStatus,
  Post,
  UseGuards,
} from '@nestjs/common';
import {obj, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {PiBody} from '../common/decorators/pi-schema.decorator.js';
import {RequestAbortSignal} from '../common/decorators/request-abort-signal.decorator.js';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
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
  run(
    @PiBody(knowledgeRunRequestSchema)
    body: Static<typeof knowledgeRunRequestSchema>,
    @RequestAbortSignal() signal: AbortSignal,
  ) {
    return this.knowledgeRuns.run(body, signal);
  }
}
