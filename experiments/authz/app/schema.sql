drop schema if exists public cascade;
create schema public;

create table companies (id text primary key);

create table people (
  id text primary key,
  company_id text not null references companies,
  role text not null check (role in ('admin', 'member', 'guest'))
);

create table teams (id text primary key, company_id text not null references companies);

create table team_members (
  team_id text not null references teams on delete cascade,
  person_id text not null references people on delete cascade,
  primary key (team_id, person_id)
);

create table folders (
  id text primary key,
  company_id text not null references companies,
  parent_id text references folders,
  owner_id text not null references people
);

create table docs (
  id text primary key,
  company_id text not null references companies,
  folder_id text not null references folders,
  author_id text not null references people,
  title text not null,
  status text not null default 'draft' check (status in ('draft', 'published')),
  locked boolean not null default false
);

create table comments (
  id text primary key,
  doc_id text not null references docs on delete cascade,
  author_id text not null references people,
  body text not null
);

create table shares (
  thing text not null,
  who text not null,
  role text not null check (role in ('viewer', 'editor')),
  expires_at timestamptz,
  primary key (thing, who)
);

create table roles (
  id text primary key,
  company_id text not null references companies,
  actions text[] not null
);

create table role_members (
  role_id text not null references roles on delete cascade,
  person_id text not null references people on delete cascade,
  primary key (role_id, person_id)
);
