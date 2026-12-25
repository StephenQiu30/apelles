import {Global, Module} from '@nestjs/common';
import {DurableHarnessService} from './durable-harness.service.js';
import {ModelsService} from './models.service.js';

@Global()
@Module({
  providers: [ModelsService, DurableHarnessService],
  exports: [ModelsService, DurableHarnessService],
})
export class PiModule {}
