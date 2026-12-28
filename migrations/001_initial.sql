CREATE TABLE memories (
 id INTEGER PRIMARY KEY,
 chat INTEGER NOT NULL,
 user INTEGER NOT NULL,
 kind TEXT NOT NULL,
 body TEXT NOT NULL,
 origin TEXT NOT NULL,
 importance INTEGER NOT NULL,
 ts INTEGER NOT NULL
);
CREATE INDEX memories_chat ON memories(chat, kind, id DESC);
CREATE INDEX memories_user ON memories(chat, user, id DESC);
CREATE VIRTUAL TABLE memory_search USING fts5(body, content='memories', content_rowid='id', tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER memory_insert AFTER INSERT ON memories BEGIN
 INSERT INTO memory_search(rowid,body) VALUES(new.id,new.body);
END;
CREATE TRIGGER memory_delete AFTER DELETE ON memories BEGIN
 INSERT INTO memory_search(memory_search,rowid,body) VALUES('delete',old.id,old.body);
END;
CREATE TABLE events (
 id INTEGER PRIMARY KEY,
 chat INTEGER NOT NULL,
 user INTEGER NOT NULL,
 kind TEXT NOT NULL,
 ts INTEGER NOT NULL
);
CREATE INDEX events_chat ON events(chat, kind, id DESC);
CREATE TABLE promises (
 id INTEGER PRIMARY KEY,
 chat INTEGER NOT NULL,
 user INTEGER NOT NULL,
 body TEXT NOT NULL,
 ts INTEGER NOT NULL,
 fulfilled INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE chats (
 id INTEGER PRIMARY KEY,
 paused INTEGER NOT NULL DEFAULT 0,
 proactive INTEGER NOT NULL DEFAULT 0,
 language TEXT NOT NULL DEFAULT ''
);
CREATE TABLE scheduled (
 chat INTEGER NOT NULL,
 day TEXT NOT NULL,
 slot INTEGER NOT NULL,
 claimed INTEGER NOT NULL,
 PRIMARY KEY(chat,day,slot)
);
CREATE INDEX scheduled_recent ON scheduled(chat, claimed DESC);
CREATE TABLE updates (id INTEGER PRIMARY KEY, ts INTEGER NOT NULL);
