import {
  Body,
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Param,
  Post,
  UseGuards,
} from '@nestjs/common';
import {
  arr,
  bool,
  int,
  map,
  obj,
  oneOf,
  opt,
  str,
} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {McpService} from './mcp.service.js';

const upsertMcpServerSchema = obj({
  id: str({minLength: 1, maxLength: 64}),
  transport: oneOf(['streamable_http', 'stdio']),
  endpoint: str({minLength: 1, maxLength: 1024}),
  enabled: opt(bool()),
  allowedTools: arr(str({minLength: 1, maxLength: 128}), {maxItems: 128}),
  pinnedSchemaHashes: opt(map(str({minLength: 64, maxLength: 64}))),
  defaultRiskLevel: opt(str({maxLength: 32})),
  requiresApproval: opt(bool()),
  timeoutMs: opt(int({minimum: 1000, maximum: 120_000})),
});

@Controller('internal/mcp')
@UseGuards(ServiceTokenGuard)
export class McpController {
  constructor(private readonly mcp: McpService) {}

  @Get('servers')
  async list() {
    const servers = await this.mcp.listServers();
    return {servers};
  }

  @Post('servers')
  @HttpCode(HttpStatus.OK)
  upsert(
    @Body(new PiSchemaValidationPipe(upsertMcpServerSchema))
    body: Static<typeof upsertMcpServerSchema>,
  ) {
    return this.mcp.upsertServer(body);
  }

  @Post('servers/:id/sync')
  @HttpCode(HttpStatus.OK)
  sync(@Param('id') id: string) {
    return this.mcp.syncServer(id);
  }
}
