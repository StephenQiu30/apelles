import {Inject, Injectable} from '@nestjs/common';
import {createProvider} from '@earendil-works/pi-ai';
import type {Api, Model, MutableModels, Provider} from '@earendil-works/pi-ai';
import {openAICompletionsApi} from '@earendil-works/pi-ai/api/openai-completions.lazy';
import {builtinModels} from '@earendil-works/pi-ai/providers/all';
import type {ModelRef} from '@earendil-works/pi-durable';
import {ModelNotConfiguredError} from '../common/filters/agent-exception.filter.js';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';

/**
 * Native `@earendil-works/pi-ai` Models registry backed by `builtinModels()`
 * (all 30+ lazy-loaded Pi providers) plus optional custom OpenAI-compatible provider.
 */
@Injectable()
export class ModelsService {
  readonly models: MutableModels;
  private defaultRef?: ModelRef;

  constructor(@Inject(agentConfig.KEY) config: AgentConfig) {
    this.models = builtinModels({
      identity: {
        userAgent: 'detailed',
        attribution: {
          name: 'apelles',
          url: 'https://github.com/StephenQiu30/apelles',
          categories: ['cloud-agent'],
        },
      },
    });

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
