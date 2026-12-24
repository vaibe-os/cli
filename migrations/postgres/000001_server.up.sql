CREATE TABLE instances (
 id bigint PRIMARY KEY, name text NOT NULL, url text NOT NULL UNIQUE
);
CREATE TABLE routes (
 src bigint REFERENCES instances, dst bigint REFERENCES instances,
 PRIMARY KEY(src,dst), CHECK(src<>dst)
);
CREATE TABLE people (
 instance bigint REFERENCES instances, account bigint NOT NULL, card text NOT NULL,
 panel boolean NOT NULL DEFAULT false, PRIMARY KEY(instance,account), UNIQUE(instance,card)
);
CREATE TABLE invitations (
 digest bytea PRIMARY KEY, instance bigint, account bigint, expires timestamptz NOT NULL,
 FOREIGN KEY(instance,account) REFERENCES people
);
CREATE TABLE devices (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 invitation bytea NOT NULL UNIQUE REFERENCES invitations, digest bytea NOT NULL UNIQUE,
 revoked boolean NOT NULL DEFAULT false
);
CREATE TABLE messages (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 src bigint REFERENCES instances, dst bigint REFERENCES instances, author bigint NOT NULL,
 parent bigint REFERENCES messages, reply_to bigint REFERENCES messages,
 body bytea NOT NULL, sent timestamptz NOT NULL DEFAULT now(),
 delivered timestamptz NOT NULL DEFAULT now(), seen timestamptz,
 decision text CHECK (decision IN ('accepted','rejected')), reason bytea, decided_by bigint,
 CHECK (src<>dst AND (parent IS NULL OR reply_to IS NULL))
);
CREATE INDEX incoming ON messages(dst,id);
CREATE INDEX outgoing ON messages(src,id);
CREATE TABLE operations (
 instance bigint, account bigint, key uuid, request bytea NOT NULL, result bigint,
 PRIMARY KEY(instance,account,key), FOREIGN KEY(instance,account) REFERENCES people
);
CREATE TABLE publications (
 instance bigint REFERENCES instances, message bigint REFERENCES messages,
 account bigint NOT NULL, operation uuid NOT NULL, iid bigint, PRIMARY KEY(instance,message),
 UNIQUE(instance,account,operation)
);
