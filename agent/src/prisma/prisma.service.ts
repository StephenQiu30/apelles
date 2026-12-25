import {Inject, Injectable, Logger} from '@nestjs/common';
import type {OnModuleDestroy, OnModuleInit} from '@nestjs/common';
import {PrismaPg} from '@prisma/adapter-pg';
import pg from 'pg';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {PrismaClient} from '../generated/prisma/client.js';

/**
 * Extracts the PostgreSQL `schema` query parameter (defaults to `agent`) so
 * `@prisma/adapter-pg` pins `search_path` and schema qualification consistently.
 */
export function resolvePgSchema(connectionString: string): string {
  try {
    const parsed = new URL(connectionString);
    const schema = parsed.searchParams.get('schema')?.trim();
    if (schema && /^[a-zA-Z_][a-zA-Z0-9_]*$/.test(schema)) {
      return schema;
    }
  } catch {
    // Fall back to default schema when URL parsing fails.
  }
  return 'agent';
}

/** Injectable PrismaClient backed by `@prisma/adapter-pg` and a dedicated pg Pool. */
@Injectable()
export class PrismaService
  extends PrismaClient
  implements OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(PrismaService.name);
  private readonly pool: pg.Pool;
  readonly schema: string;

  constructor(@Inject(agentConfig.KEY) config: AgentConfig) {
    const schema = resolvePgSchema(config.databaseUrl);
    const pool = new pg.Pool({
      connectionString: config.databaseUrl,
      max: config.databasePoolMax,
    });
    const adapter = new PrismaPg(pool, {schema});
    super({adapter});
    this.pool = pool;
    this.schema = schema;
  }

  async onModuleInit(): Promise<void> {
    await this.$connect();
    await this.healthCheck();
    this.logger.log(`Connected to PostgreSQL schema "${this.schema}"`);
  }

  async healthCheck(): Promise<void> {
    await this.$queryRaw`SELECT 1`;
  }

  async onModuleDestroy(): Promise<void> {
    await this.$disconnect();
    await this.pool.end();
  }
}
