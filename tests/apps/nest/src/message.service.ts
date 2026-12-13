import { Injectable } from "@nestjs/common";

import { message } from "./message.js";

@Injectable()
export class MessageService {
  read(): string {
    return message;
  }
}
