import { Module } from "@nestjs/common";

import { AppController } from "./app.controller.js";
import { MessageService } from "./message.service.js";

@Module({ controllers: [AppController], providers: [MessageService] })
export class AppModule {}
