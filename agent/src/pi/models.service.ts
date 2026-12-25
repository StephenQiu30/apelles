import {Inject, Injectable} from '@nestjs/common';
import {createModels, createProvider} from '@earendil-works/pi-ai';
import type {Api, Model, MutableModels, Provider} from '@earendil-works/pi-ai';
import {openAICompletionsApi} from '@earendil-works/pi-ai/api/openai-completions.lazy';
import {anthropicProvider} from '@earendil-works/pi-ai/providers/anthropic';
import {deepseekProvider} from '@earendil-works/pi-ai/providers/deepseek';
import {googleProvider} from '@earendil-works/pi-ai/providers/google';
import {openaiProvider} from '@earendil-works/pi-ai/providers/openai';
import {openrouterProvider} from '@earendil-works/pi-ai/providers/openrouter';
import {vercelAIGatewayProvider} from '@earendil-works/pi-ai/providers/vercel-ai-gateway';
import type {ModelRef} from '@earendil-works/pi-durable';
import {ModelNotConfiguredError} from '../common/filters/agent-exception.filter.js';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';

/**
 * Native `@earendil-works/pi-ai` Models registry owning built-in and custom providers.
 * Replaces the legacy Vercel AI SDK bridge completely.
 */
@Injectable()
export class ModelsService {
  readonly models: MutableModels;
  private defaultRef?: ModelRef;

  constructor(@Inject(agentConfig.KEY) config: AgentConfig) {
    this.models = createModels({
      identity: {
        userAgent: 'detailed',
        attribution: {
          name: 'apelles',
          url: 'https://github.com/StephenQiu30/apelles',
          categories: ['cloud-agent'],
        },
      },
    });

    this.models.setProvider(vercelAIGatewayProvider());
    this.models.setProvider(openaiProvider());
    this.models.setProvider(anthropicProvider());
    this.models.setProvider(deepseekProvider());
    this.models.setProvider(googleProvider());
    this.models.setProvider(openrouterProvider());

    if (config.customProvider) {
      const custom = config.customProvider;
      this.models.setProvider(
        createProvider({
          id: custom.id,
          name: custom.id,
          baseUrl: custom.baseUrl,
          auth: {
            apiKey: {
              name: `${custom.id} API key`,
              resolve: async () => ({
                auth: {apiKey: custom.apiKey},
                source: 'config',
              }),
              check: async () => ({type: 'api_key', source: 'config'}),
            },
          },
          models: [
            {
              id: custom.modelId,
              name: custom.modelId,
              api: 'openai-completions',
              provider: custom.id,
              baseUrl: custom.baseUrl,
              reasoning: custom.reasoning,
              input: ['text'],
              cost: {input: 0, output: 0, cacheRead: 0, cacheWrite: 0},
              contextWindow: custom.contextWindow,
              maxTokens: custom.maxOutputTokens,
            },
          ],
          api: openAICompletionsApi(),
        }),
      );
    }

    if (config.defaultModel) {
      this.defaultRef = {
        provider: config.defaultModel.provider,
        modelId: config.defaultModel.modelId,
      };
    }
  }

  /** Registers or overrides a Pi provider dynamically (e.g. `fauxProvider()` in tests). */
  setProvider(provider: Provider<Api>): void {
    this.models.setProvider(provider);
  }

  setDefaultModel(ref: ModelRef): void {
    this.defaultRef = ref;
  }

  getDefaultModelRef(): ModelRef | undefined {
    return this.defaultRef;
  }

  getDefaultModelRefOrThrow(): ModelRef {
    if (!this.defaultRef) {
      throw new ModelNotConfiguredError();
    }
    return this.defaultRef;
  }

  resolveModel(ref?: ModelRef): Model<Api> {
    const target = ref ?? this.getDefaultModelRefOrThrow();
    const found = this.models.getModel(target.provider, target.modelId);
    if (!found) {
      throw new ModelNotConfiguredError(
        `未在 Pi Models 中找到模型 ${target.provider}/${target.modelId}`,
      );
    }
    return found;
  }

  isConfigured(): boolean {
    return (
      this.defaultRef !== undefined &&
      this.models.getModel(
        this.defaultRef.provider,
        this.defaultRef.modelId,
      ) !== undefined
    );
  }
}
