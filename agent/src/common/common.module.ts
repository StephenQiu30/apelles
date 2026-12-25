import {Global, Module} from '@nestjs/common';
import {APP_FILTER} from '@nestjs/core';
import {AgentExceptionFilter} from './filters/agent-exception.filter.js';
import {ServiceTokenGuard} from './guards/service-token.guard.js';

@Global()
@Module({
  providers: [
    ServiceTokenGuard,
    {
      provide: APP_FILTER,
      useClass: AgentExceptionFilter,
    },
  ],
  exports: [ServiceTokenGuard],
})
export class CommonModule {}
