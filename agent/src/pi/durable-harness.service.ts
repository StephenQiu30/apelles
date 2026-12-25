import {Inject, Injectable, Logger, Optional} from '@nestjs/common';
import type {OnModuleDestroy, OnModuleInit} from '@nestjs/common';
import {
  BACKGROUND_CONTEXT,
  withAbortSignal,
} from '@earendil-works/chord/context';
import type {Context} from '@earendil-works/chord/context';
import {
  createRegistry,
  Harness,
  MemoryStorage,
} from '@earendil-works/pi-durable';
import type {Extension, Registry, Storage} from '@earendil-works/pi-durable';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {PrismaService} from '../prisma/prisma.service.js';
import {createApprovalGateExtension} from './extensions/approval-gate.extension.js';
import {createCoreGuardExtension} from './extensions/core-guard.extension.js';
import {ModelsService} from './models.service.js';
import {PrismaDurableStorage} from './prisma-durable-storage.js';

export function toChordContext(signal?: AbortSignal): Context {
  return signal
    ? withAbortSignal(signal, BACKGROUND_CONTEXT)
    : BACKGROUND_CONTEXT;
}

/**
 * Owns the singleton Pi Durable `Harness`, its `Registry` of native extensions,
 * and the `PrismaDurableStorage` (or `MemoryStorage` in isolated unit tests).
 */
@Injectable()
export class DurableHarnessService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(DurableHarnessService.name);
  readonly registry: Registry = createRegistry();
  private readonly approvalRequiredTools = new Set<string>();
  private harness?: Harness;
  private storage?: Storage;

  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    private readonly modelsService: ModelsService,
    @Optional() private readonly prisma?: PrismaService,
  ) {
    this.registry.install(createCoreGuardExtension());
    this.registry.install(
      createApprovalGateExtension({
        requiresApproval: (toolName) =>
          this.approvalRequiredTools.has(toolName),
      }),
    );
  }

  /** Marks or unmarks a tool name as requiring durable HITL signal approval. */
  setToolApprovalRequired(toolName: string, required: boolean): void {
    if (required) {
      this.approvalRequiredTools.add(toolName);
    } else {
      this.approvalRequiredTools.delete(toolName);
    }
  }

  installExtension(extension: Extension): void {
    this.registry.install(extension);
  }

  async onModuleInit(): Promise<void> {
    if (this.config.storageMode === 'prisma') {
      if (!this.prisma) {
        throw new Error(
          'AGENT_STORAGE_MODE=prisma requires PrismaService to be available',
        );
      }
      this.storage = await PrismaDurableStorage.open(this.prisma, {
        schema: this.prisma.schema,
        disconnectOnClose: false,
      });
    } else {
      this.storage = new MemoryStorage();
    }

    this.harness = await Harness.open(
      this.storage,
      {
        models: this.modelsService.models,
        registry: this.registry,
        identity: {
          userAgent: 'detailed',
          attribution: {
            name: 'apelles',
            url: 'https://github.com/StephenQiu30/apelles',
            categories: ['cloud-agent'],
          },
        },
        settings: {
          toolExecution: 'parallel',
          stream: {timeoutMs: this.config.timeoutMs},
          retry: {maxRetries: 2},
          compaction: {
            enabled: true,
            reserveTokens: 16_384,
            keepRecentTokens: 20_000,
            backgroundTokens: 32_768,
          },
          progress: {
            partialIntervalMs: 50,
            outputIntervalMs: 100,
            persistWithinMs: 1_000,
          },
        },
        onReport: (report) => {
          this.logger.warn(
            `Pi Durable report [${report.kind}]: ${report.error instanceof Error ? report.error.message : String(report.error)}`,
          );
        },
      },
      BACKGROUND_CONTEXT,
    );
    this.harness.resume();
    this.logger.log(
      `Pi Durable Harness opened with ${this.config.storageMode} storage`,
    );
  }

  getHarness(): Harness {
    if (!this.harness) {
      throw new Error('Pi Durable Harness has not been initialized yet');
    }
    return this.harness;
  }

  isReady(): boolean {
    return this.harness !== undefined;
  }

  async onModuleDestroy(): Promise<void> {
    if (this.harness) {
      await this.harness.close(BACKGROUND_CONTEXT);
      this.harness = undefined;
    }
    this.storage = undefined;
  }
}
