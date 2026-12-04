-- The person asking, set by the app at the start of every transaction.
create function me() returns text language sql stable as
$$ select current_setting('app.person', true) $$;

-- What an agent may do. Everything, when it isn't set.
create function agent_can(action text) returns boolean language sql stable as
$$ select coalesce(action = any (string_to_array(nullif(current_setting('app.only', true), ''), ',')), true) $$;

-- The folder and every folder it is in.
create function chain(folder text) returns setof text language sql stable security definer as $$
  with recursive up as (
    select id, parent_id from folders where id = folder
    union all
    select folders.id, folders.parent_id from folders join up on folders.id = up.parent_id
  )
  select id from up
$$;

create function shared(person text, things text[], roles text[]) returns boolean
language sql stable security definer as $$
  select exists (
    select from shares
    where thing = any (things)
      and role = any (roles)
      and (expires_at is null or expires_at > now())
      and (who = 'person:' || person
        or who in (select 'team:' || team_id from team_members where person_id = person))
  )
$$;

create function owns(person text, folder text) returns boolean
language sql stable security definer as $$
  select exists (select from folders where id in (select chain(folder)) and owner_id = person)
$$;

create function folder_things(folder text) returns text[] language sql stable as
$$ select array_agg('folder:' || id) from chain(folder) as id $$;

create function folder_can(person text, action text, folder folders) returns boolean
language sql stable security definer as $$
  select coalesce((
    select p.role = 'admin' or owns(p.id, folder.id) or case action
        when 'add' then shared(p.id, folder_things(folder.id), '{editor}')
        when 'view' then shared(p.id, folder_things(folder.id), '{editor,viewer}')
        else false
      end
    from people p
    where p.id = person and p.company_id = folder.company_id
  ), false)
$$;

create function doc_can(person text, action text, doc docs) returns boolean
language sql stable security definer as $$
  select coalesce((
    select not (doc.locked and action in ('edit', 'delete'))
      and not (doc.author_id = p.id and action = 'publish')
      and (
        p.role = 'admin'
        or exists (
          select from role_members join roles on roles.id = role_id
          where person_id = p.id and company_id = doc.company_id and action = any (actions)
        )
        or (doc.author_id = p.id and action in ('view', 'edit', 'delete', 'share'))
        or (owns(p.id, doc.folder_id) and action in ('view', 'edit', 'share'))
        or (p.role = 'member' and doc.status = 'published' and action = 'view')
        or (action in ('view', 'edit') and shared(
          p.id,
          folder_things(doc.folder_id) || ('doc:' || doc.id),
          case action when 'view' then '{editor,viewer}'::text[] else '{editor}' end
        ))
      )
    from people p
    where p.id = person and p.company_id = doc.company_id
  ), false)
$$;

create function comment_can(person text, action text, comment comments) returns boolean
language sql stable security definer as $$
  select action = 'delete' and (
    comment.author_id = person
    or exists (select from docs where id = comment.doc_id and doc_can(person, 'edit', docs))
  )
$$;

-- Everything above is functions. These lines are the row-level security itself.
alter table docs enable row level security;
create policy view on docs for select using (agent_can('view') and doc_can(me(), 'view', docs));
create policy remove on docs for delete using (agent_can('delete') and doc_can(me(), 'delete', docs));
-- Publishing and locking are updates too, and a policy can't see which column is changing.
create policy change on docs for update using (agent_can('edit') and doc_can(me(), 'edit', docs));

do $$ begin
  create role docs_app nologin;
exception when duplicate_object then null;
end $$;
grant usage on schema public to docs_app;
grant select, insert, update, delete on all tables in schema public to docs_app;
