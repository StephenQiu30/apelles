import {
  BadRequestException,
  Body,
  Controller,
  HttpCode,
  HttpStatus,
  Param,
  ParseIntPipe,
  Post,
  Query,
  Res,
  Sse,
  UseGuards,
} from '@nestjs/common';
import type {MessageEvent} from '@nestjs/common';
import {
  arr,
  bool,
  int,
  obj,
  oneOf,
  opt,
  str,
  unknown as unknownSchema,
} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import type {FastifyReply} from 'fastify';
import type {Observable} from 'rxjs';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {ConversationsService} from './conversations.service.js';

const sourceRefSchema = obj({
  sourceId: str({minLength: 1, maxLength: 128}),
  versionId: str({maxLength: 128}),
});

const ensureConversationSchema = obj({
  workspaceId: opt(str({minLength: 1, maxLength: 128})),
  userId: opt(str({minLength: 1, maxLength: 64})),
  sessionKey: opt(str({minLength: 1, maxLength: 128})),
  role: opt(str({minLength: 1, maxLength: 64})),
  model: opt(
    obj({
      provider: str({minLength: 1, maxLength: 64}),
      modelId: str({minLength: 1, maxLength: 128}),
    }),
  ),
  maxTurns: opt(int({minimum: 1, maximum: 64})),
  allowedSkillIds: opt(arr(str({minLength: 1, maxLength: 64}), {maxItems: 64})),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
  enableMemory: opt(bool()),
});

const submitBodySchema = obj({
  type: opt(oneOf(['input', 'continue'])),
  content: opt(str({minLength: 1, maxLength: 8192})),
  requestId: opt(str({minLength: 1, maxLength: 128})),
  whenBusy: opt(oneOf(['steer', 'followUp', 'reject'])),
  whenIdle: opt(oneOf(['run', 'reject'])),
  forcedMode: opt(
    oneOf([
      'direct_chat',
      'grounded_qa',
      'tool_action',
      'deep_research',
      'clarify',
    ]),
  ),
  revokedSourceRefs: opt(arr(sourceRefSchema, {maxItems: 64})),
  wait: opt(bool()),
});

const compactBodySchema = obj({
  instructions: opt(str({maxLength: 1024})),
});

const signalBodySchema = obj({
  key: opt(str({minLength: 1, maxLength: 128})),
  toolName: opt(str({minLength: 1, maxLength: 128})),
  args: opt(unknownSchema()),
  allow: bool(),
  reason: opt(str({maxLength: 512})),
});

function createDisconnectSignal(reply: FastifyReply): {
  signal: AbortSignal;
  cleanup: () => void;
} {
  const controller = new AbortController();
  const onClose = () => controller.abort();
  reply.raw.once('close', onClose);
  if (reply.raw.destroyed) {
    controller.abort();
  }
  return {
    signal: controller.signal,
    cleanup: () => reply.raw.off('close', onClose),
  };
}

@Controller('internal')
@UseGuards(ServiceTokenGuard)
export class ConversationsController {
  constructor(private readonly conversations: ConversationsService) {}

  @Post('conversations')
  @HttpCode(HttpStatus.OK)
  async ensure(
    @Body(new PiSchemaValidationPipe(ensureConversationSchema))
    body: Static<typeof ensureConversationSchema>,
  ) {
    const conversation = await this.conversations.ensureConversation(body);
    return {conversationId: Number(conversation.id)};
  }

  @Post('conversations/:id/submissions')
  @HttpCode(HttpStatus.OK)
  async submit(
    @Param('id', ParseIntPipe) id: number,
    @Body(new PiSchemaValidationPipe(submitBodySchema))
    body: Static<typeof submitBodySchema>,
    @Res({passthrough: true}) reply: FastifyReply,
  ) {
    const {signal, cleanup} = createDisconnectSignal(reply);
    try {
      return await this.conversations.submit(
        id,
        {
          type: body.type ?? 'input',
          ...(body.content !== undefined ? {content: body.content} : {}),
          ...(body.requestId !== undefined ? {requestId: body.requestId} : {}),
          ...(body.whenBusy !== undefined ? {whenBusy: body.whenBusy} : {}),
          ...(body.whenIdle !== undefined ? {whenIdle: body.whenIdle} : {}),
          ...(body.forcedMode !== undefined
            ? {forcedMode: body.forcedMode}
            : {}),
          ...(body.revokedSourceRefs !== undefined
            ? {revokedSourceRefs: body.revokedSourceRefs}
            : {}),
          ...(body.wait !== undefined ? {wait: body.wait} : {}),
        },
        signal,
      );
    } finally {
      cleanup();
    }
  }

  @Sse('conversations/:id/stream')
  stream(
    @Param('id', ParseIntPipe) id: number,
    @Query('from') fromRaw?: string,
  ): Observable<MessageEvent> {
    let fromEntryId: number | undefined;
    if (fromRaw !== undefined && fromRaw.trim() !== '') {
      const parsed = Number(fromRaw);
      if (!Number.isSafeInteger(parsed) || parsed < 0) {
        throw new BadRequestException({error: 'from 必须是非负整数 Entry ID'});
      }
      fromEntryId = parsed;
    }
    return this.conversations.stream(id, fromEntryId);
  }

  @Post('conversations/:id/abort')
  @HttpCode(HttpStatus.OK)
  abort(@Param('id', ParseIntPipe) id: number) {
    return this.conversations.abort(id);
  }

  @Post('conversations/:id/compact')
  @HttpCode(HttpStatus.OK)
  compact(
    @Param('id', ParseIntPipe) id: number,
    @Body(new PiSchemaValidationPipe(compactBodySchema))
    body: Static<typeof compactBodySchema>,
  ) {
    return this.conversations.compact(id, body.instructions);
  }

  @Post('signals/:taskId')
  @HttpCode(HttpStatus.OK)
  deliverSignal(
    @Param('taskId', ParseIntPipe) taskId: number,
    @Body(new PiSchemaValidationPipe(signalBodySchema))
    body: Static<typeof signalBodySchema>,
  ) {
    return this.conversations.deliverApprovalSignal(taskId, body);
  }
}
