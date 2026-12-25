import {
  Body,
  Controller,
  Delete,
  HttpCode,
  HttpStatus,
  Param,
  Post,
  Query,
  UseGuards,
} from '@nestjs/common';
import {arr, bool, int, obj, oneOf, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {MemoryService} from './memory.service.js';

const sourceRefSchema = obj({
  sourceId: str({minLength: 1, maxLength: 128}),
  versionId: str({maxLength: 128}),
});

const saveMemoryBodySchema = obj({
  workspaceId: str({minLength: 1, maxLength: 128}),
  userId: str({minLength: 1, maxLength: 64}),
  scope: opt(oneOf(['user', 'workspace'])),
  kind: oneOf(['preference', 'fact', 'decision', 'constraint']),
  summary: str({minLength: 1, maxLength: 2000}),
  tags: opt(arr(str({minLength: 1, maxLength: 64}), {maxItems: 16})),
  sourceRunId: opt(str({maxLength: 128})),
  sourceRefs: opt(arr(sourceRefSchema, {maxItems: 32})),
  importance: opt(int({minimum: 1, maximum: 5})),
  expiresAt: opt(str({maxLength: 64})),
});

const recallMemoryBodySchema = obj({
  workspaceId: str({minLength: 1, maxLength: 128}),
  userId: str({minLength: 1, maxLength: 64}),
  query: opt(str({maxLength: 512})),
  kind: opt(oneOf(['preference', 'fact', 'decision', 'constraint'])),
  includeWorkspace: opt(bool()),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
  limit: opt(int({minimum: 1, maximum: 32})),
});

const revokeSourceBodySchema = obj({
  workspaceId: str({minLength: 1, maxLength: 128}),
  sourceId: str({minLength: 1, maxLength: 128}),
  versionId: opt(str({maxLength: 128})),
});

const deleteQuerySchema = obj({
  workspaceId: str({minLength: 1, maxLength: 128}),
  userId: str({minLength: 1, maxLength: 64}),
});

@Controller('internal/memories')
@UseGuards(ServiceTokenGuard)
export class MemoryController {
  constructor(private readonly memory: MemoryService) {}

  @Post()
  @HttpCode(HttpStatus.CREATED)
  save(
    @Body(new PiSchemaValidationPipe(saveMemoryBodySchema))
    body: Static<typeof saveMemoryBodySchema>,
  ) {
    return this.memory.saveMemory(body);
  }

  @Post('recall')
  @HttpCode(HttpStatus.OK)
  async recall(
    @Body(new PiSchemaValidationPipe(recallMemoryBodySchema))
    body: Static<typeof recallMemoryBodySchema>,
  ) {
    const memories = await this.memory.recallMemories(body);
    return {memories};
  }

  @Delete(':id')
  @HttpCode(HttpStatus.NO_CONTENT)
  async forget(
    @Param('id') id: string,
    @Query(new PiSchemaValidationPipe(deleteQuerySchema))
    query: Static<typeof deleteQuerySchema>,
  ) {
    await this.memory.forgetMemory(query.workspaceId, query.userId, id);
  }

  @Post('revoke-source')
  @HttpCode(HttpStatus.OK)
  async revokeBySource(
    @Body(new PiSchemaValidationPipe(revokeSourceBodySchema))
    body: Static<typeof revokeSourceBodySchema>,
  ) {
    const revokedCount = await this.memory.revokeBySource(body.workspaceId, {
      sourceId: body.sourceId,
      versionId: body.versionId ?? '',
    });
    return {revokedCount};
  }
}
