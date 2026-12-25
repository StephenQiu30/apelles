import {Module} from '@nestjs/common';
import type {OnModuleInit} from '@nestjs/common';
import {DurableHarnessService} from '../pi/durable-harness.service.js';
import {MemoryController} from './memory.controller.js';
import {createMemoryExtension} from './memory.extension.js';
import {MemoryService} from './memory.service.js';

@Module({
  controllers: [MemoryController],
  providers: [MemoryService],
  exports: [MemoryService],
})
export class MemoryModule implements OnModuleInit {
  constructor(
    private readonly harness: DurableHarnessService,
    private readonly memory: MemoryService,
  ) {}

  onModuleInit(): void {
    this.harness.installExtension(createMemoryExtension(this.memory));
  }
}
