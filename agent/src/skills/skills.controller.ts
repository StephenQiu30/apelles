import {
  Body,
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Post,
  UseGuards,
} from '@nestjs/common';
import {arr, obj, opt, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';
import {ServiceTokenGuard} from '../common/guards/service-token.guard.js';
import {PiSchemaValidationPipe} from '../common/pipes/pi-schema.pipe.js';
import {SkillsService} from './skills.service.js';

const syncSkillsBodySchema = obj({
  dir: str({minLength: 1, maxLength: 512}),
  enabledIds: opt(arr(str({minLength: 1, maxLength: 64}), {maxItems: 128})),
});

@Controller('internal/skills')
@UseGuards(ServiceTokenGuard)
export class SkillsController {
  constructor(private readonly skills: SkillsService) {}

  @Get()
  async list() {
    const skills = await this.skills.listCatalog();
    return {skills};
  }

  @Post('sync')
  @HttpCode(HttpStatus.OK)
  sync(
    @Body(new PiSchemaValidationPipe(syncSkillsBodySchema))
    body: Static<typeof syncSkillsBodySchema>,
  ) {
    return this.skills.syncFromDirectory(body.dir, body.enabledIds);
  }
}
