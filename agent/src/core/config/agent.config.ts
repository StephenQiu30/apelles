import {registerAs} from '@nestjs/config';
import {compile, int, oneOf, str} from '@earendil-works/pi-schema';
import type {ParseResult} from '@earendil-works/pi-schema';

export const defaultDatabaseUrl =
  'postgres://apelles:apelles-local@127.0.0.1:5432/apelles?schema=agent';

const portValidator = compile(int({minimum: 1, maximum: 65535}), {
  coerce: true,
});
const positiveIntValidator = compile(int({minimum: 1}), {coerce: true});
const timeoutValidator = compile(int({minimum: 1000, maximum: 2_147_483_647}), {
  coerce: true,
});
const boolFlagValidator = compile(oneOf(['true', 'false']));
const storageModeValidator = compile(oneOf(['prisma', 'memory']));
const nonEmptyStrValidator = compile(str({minLength: 1}));

function unwrap<T>(result: ParseResult<T>, label: string): T {
  if (!result.ok) {
    const reason = result.errors
      .map((err) => `${err.path || label}: ${err.message}`)
      .join('; ');
    throw new Error(`${label} 配置无效: ${reason}`);
  }
  return result.value;
}

function parseUrl(raw: string, label: string): URL {
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    throw new Error(`${label} 必须是合法 URL`);
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error(`${label} 仅支持 http/https 协议`);
  }
  return parsed;
}

function parsePgUrl(raw: string): string {
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    throw new Error('AGENT_DATABASE_URL 必须是合法 PostgreSQL 连接串');
  }
  if (parsed.protocol !== 'postgres:' && parsed.protocol !== 'postgresql:') {
    throw new Error('AGENT_DATABASE_URL 必须使用 postgres:// 或 postgresql://');
  }
  return raw;
}

function parseBroker(address: string): string {
  const trimmed = address.trim();
  const match = /^(?:[a-zA-Z0-9.-]+|\[[a-fA-F0-9:]+\]):(\d+)$/.exec(trimmed);
  if (!match?.[1]) {
    throw new Error('Kafka 地址格式应为 host:port');
  }
  unwrap(portValidator.parse(match[1]), 'KAFKA_BROKERS');
  return trimmed;
}

export interface CustomOpenAiProviderConfig {
  id: string;
  baseUrl: string;
  apiKey: string;
  modelId: string;
  contextWindow: number;
  maxOutputTokens: number;
  reasoning: boolean;
}

export interface PiModelSelectionConfig {
  provider: string;
  modelId: string;
}

export interface AgentTaskConsumerConfig {
  token: string;
  brokers: string[];
  origin: URL;
  groupId: string;
  topic?: string;
}

export interface AgentSkillsSyncConfig {
  dir: string;
  enabledIds: string[];
}

export interface AgentConfig {
  host: string;
  port: number;
  token?: string;
  databaseUrl: string;
  databasePoolMax: number;
  maxTurns: number;
  timeoutMs: number;
  defaultModel?: PiModelSelectionConfig;
  customProvider?: CustomOpenAiProviderConfig;
  storageMode: 'prisma' | 'memory';
  brokers?: string[];
  tasks?: AgentTaskConsumerConfig;
  skills?: AgentSkillsSyncConfig;
  backendOrigin?: URL;
}

/** Reads and validates environment settings using `@earendil-works/pi-schema`. */
export function loadConfig(env: NodeJS.ProcessEnv): AgentConfig {
  const host = env.AGENT_HOST?.trim() || '127.0.0.1';
  const port = unwrap(
    portValidator.parse(env.AGENT_PORT?.trim() || 3124),
    'AGENT_PORT',
  );
  const token = env.AGENT_SERVICE_TOKEN?.trim() || undefined;
  const databaseUrl = parsePgUrl(
    env.AGENT_DATABASE_URL?.trim() || defaultDatabaseUrl,
  );
  const databasePoolMax = unwrap(
    positiveIntValidator.parse(env.AGENT_DB_POOL_MAX?.trim() || 10),
    'AGENT_DB_POOL_MAX',
  );
  const maxTurns = unwrap(
    positiveIntValidator.parse(env.AGENT_MAX_TURNS?.trim() || 12),
    'AGENT_MAX_TURNS',
  );
  const timeoutMs = unwrap(
    timeoutValidator.parse(env.AGENT_RUN_TIMEOUT_MS?.trim() || 90_000),
    'AGENT_RUN_TIMEOUT_MS',
  );
  const storageMode = unwrap(
    storageModeValidator.validate(env.AGENT_STORAGE_MODE?.trim() || 'prisma'),
    'AGENT_STORAGE_MODE',
  );

  // Native Pi provider + model selection (with clean fallback to legacy AI_GATEWAY_* vars).
  const customBaseUrl =
    env.PI_CUSTOM_BASE_URL?.trim() || env.AI_GATEWAY_BASE_URL?.trim();
  const customApiKey =
    env.PI_CUSTOM_API_KEY?.trim() || env.AI_GATEWAY_API_KEY?.trim();
  const configuredProvider = env.PI_DEFAULT_PROVIDER?.trim();
  const configuredModelId =
    env.PI_DEFAULT_MODEL?.trim() || env.AI_GATEWAY_MODEL?.trim();

  const contextWindow = unwrap(
    positiveIntValidator.parse(env.AGENT_CONTEXT_WINDOW?.trim() || 128_000),
    'AGENT_CONTEXT_WINDOW',
  );
  const maxOutputTokens = unwrap(
    positiveIntValidator.parse(env.AGENT_MAX_OUTPUT_TOKENS?.trim() || 4096),
    'AGENT_MAX_OUTPUT_TOKENS',
  );
  const reasoning =
    unwrap(
      boolFlagValidator.validate(env.PI_CUSTOM_REASONING?.trim() || 'false'),
      'PI_CUSTOM_REASONING',
    ) === 'true';

  let customProvider: CustomOpenAiProviderConfig | undefined;
  let defaultModel: PiModelSelectionConfig | undefined;

  if (customBaseUrl && configuredModelId) {
    parseUrl(customBaseUrl, 'PI_CUSTOM_BASE_URL');
    const resolvedModelId = unwrap(
      nonEmptyStrValidator.validate(configuredModelId),
      'PI_DEFAULT_MODEL',
    );
    const providerId = configuredProvider || 'apelles-custom';
    customProvider = {
      id: providerId,
      baseUrl: customBaseUrl,
      apiKey: customApiKey || '',
      modelId: resolvedModelId,
      contextWindow,
      maxOutputTokens,
      reasoning,
    };
    defaultModel = {
      provider: providerId,
      modelId: resolvedModelId,
    };
  } else if (configuredProvider && configuredModelId) {
    defaultModel = {
      provider: unwrap(
        nonEmptyStrValidator.validate(configuredProvider),
        'PI_DEFAULT_PROVIDER',
      ),
      modelId: unwrap(
        nonEmptyStrValidator.validate(configuredModelId),
        'PI_DEFAULT_MODEL',
      ),
    };
  } else if (configuredModelId && env.AI_GATEWAY_API_KEY?.trim()) {
    defaultModel = {
      provider: 'vercel-ai-gateway',
      modelId: unwrap(
        nonEmptyStrValidator.validate(configuredModelId),
        'AI_GATEWAY_MODEL',
      ),
    };
  }

  const brokersRaw = env.KAFKA_BROKERS?.trim();
  const brokers = brokersRaw
    ? brokersRaw.split(',').map((item) => parseBroker(item))
    : undefined;

  const backendOrigin = env.AGENT_BACKEND_URL?.trim()
    ? parseUrl(env.AGENT_BACKEND_URL.trim(), 'AGENT_BACKEND_URL')
    : undefined;

  const tasksEnabled =
    unwrap(
      boolFlagValidator.validate(env.AGENT_TASKS_ENABLED?.trim() || 'false'),
      'AGENT_TASKS_ENABLED',
    ) === 'true';
  if (tasksEnabled && (!token || !defaultModel || !brokers || !backendOrigin)) {
    throw new Error(
      '启用 AGENT_TASKS_ENABLED 需要同时配置 AGENT_SERVICE_TOKEN、默认 Pi 模型、KAFKA_BROKERS 与 AGENT_BACKEND_URL',
    );
  }
  const tasks: AgentTaskConsumerConfig | undefined =
    tasksEnabled && token && brokers && backendOrigin
      ? {
          token,
          brokers,
          origin: backendOrigin,
          groupId: env.AGENT_TASK_GROUP?.trim() || 'apelles-agent-steps',
          ...(env.AGENT_TASK_TOPIC?.trim()
            ? {topic: env.AGENT_TASK_TOPIC.trim()}
            : {}),
        }
      : undefined;

  const skillsDir = env.AGENT_SKILLS_DIR?.trim();
  const enabledIds = (env.AGENT_ENABLED_SKILLS ?? '')
    .split(',')
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
  const skills =
    skillsDir && enabledIds.length > 0
      ? {dir: skillsDir, enabledIds}
      : undefined;

  return {
    host,
    port,
    ...(token ? {token} : {}),
    databaseUrl,
    databasePoolMax,
    maxTurns,
    timeoutMs,
    ...(defaultModel ? {defaultModel} : {}),
    ...(customProvider ? {customProvider} : {}),
    storageMode,
    ...(brokers ? {brokers} : {}),
    ...(tasks ? {tasks} : {}),
    ...(skills ? {skills} : {}),
    ...(backendOrigin ? {backendOrigin} : {}),
  };
}

export const agentConfig = registerAs('agent', () => loadConfig(process.env));
