import { setTimeout as wait } from "node:timers/promises";

import { Body, Controller, Get, HttpCode, Post, Req, Res } from "@nestjs/common";
import type { Request, Response } from "express";

import { MessageService } from "./message.service.js";

@Controller()
export class AppController {
  constructor(private readonly messages: MessageService) {}

  @Get()
  root(): string {
    return this.messages.read();
  }

  @Get("echo/*path")
  echo(@Req() request: Request): string {
    return request.originalUrl;
  }

  @Post("length")
  @HttpCode(200)
  length(@Body() body: Buffer): string {
    return String(body.length);
  }

  @Get("cookies")
  cookies(@Res() response: Response): void {
    response.cookie("a", "1").cookie("b", "2").status(204).end();
  }

  @Get("stream")
  async stream(@Res() response: Response): Promise<void> {
    response.write("first\n");
    await wait(1500);
    response.end("second\n");
  }
}
