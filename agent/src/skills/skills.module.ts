import {Module} from '@nestjs/common';
import type {OnModuleInit} from '@nestjs/common';
import {DurableHarnessService} from '../pi/durable-harness.service.js';
import {SkillsController} from './skills.controller.js';
import {createSkillsExtension} from './skills.extension.js';
import {SkillsService} from './skills.service.js';

@Module({
  controllers: [SkillsController],
  providers: [SkillsService],
  exports: [SkillsService],
})
export class SkillsModule implements OnModuleInit {
  constructor(
    private readonly harness: DurableHarnessService,
    private readonly skills: SkillsService,
  ) {}

  onModuleInit(): void {
    this.harness.installExtension(createSkillsExtension(this.skills));
  }
}
