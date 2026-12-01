"""Capture disposable replacement-test messages on a private Compose network."""
from pathlib import Path
import json
from socketserver import StreamRequestHandler, ThreadingTCPServer
from uuid import uuid4


mailbox = Path("/tmp/goodsentry-fixture-mail")
mailbox.mkdir(exist_ok=True)


class Sink(StreamRequestHandler):
    def reply(self, line):
        self.wfile.write(line + b"\r\n")
        self.wfile.flush()

    def handle(self):
        sender = recipient = ""
        self.reply(b"220 replacement SMTP fixture")
        for line in self.rfile:
            command = line.rstrip(b"\r\n")
            upper = command.upper()
            if upper.startswith((b"EHLO ", b"HELO ")):
                self.reply(b"250 replacement-smtp")
            elif upper.startswith(b"MAIL FROM:"):
                sender = command.partition(b":")[2].strip().strip(b"<>").decode()
                self.reply(b"250 OK")
            elif upper.startswith(b"RCPT TO:"):
                recipient = command.partition(b":")[2].strip().strip(b"<>").decode()
                if recipient in {"candidate-rejected-mail@example.com", "candidate-resend-rejected@example.com",
                                 "candidate-profile-add-rejected@example.com", "candidate-profile-resend-rejected@example.com"}:
                    self.reply(b"550 disposable fixture rejects this recipient")
                else:
                    self.reply(b"250 OK")
            elif upper == b"DATA":
                self.reply(b"354 send message")
                message = bytearray()
                for body_line in self.rfile:
                    if body_line == b".\r\n":
                        break
                    message.extend(body_line[1:] if body_line.startswith(b"..") else body_line)
                record = {"from": sender, "recipient": recipient, "message": message.decode()}
                temporary = mailbox / (uuid4().hex + ".tmp")
                temporary.write_text(json.dumps(record))
                temporary.rename(temporary.with_suffix(".json"))
                self.reply(b"250 accepted")
            elif upper == b"QUIT":
                self.reply(b"221 closing")
                return
            else:
                self.reply(b"500 unsupported fixture command")


with ThreadingTCPServer(("0.0.0.0", 1025), Sink) as server:
    server.daemon_threads = True
    server.serve_forever()
