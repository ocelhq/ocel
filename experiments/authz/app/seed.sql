insert into companies values ('acme'), ('globex');

insert into people values
  ('ann', 'acme', 'admin'),
  ('ben', 'acme', 'member'),
  ('cat', 'acme', 'member'),
  ('dan', 'acme', 'member'),
  ('eve', 'acme', 'guest'),
  ('gus', 'globex', 'admin');

insert into teams values ('design', 'acme');
insert into team_members values ('design', 'cat');

insert into folders values
  ('handbook', 'acme', null, 'ann'),
  ('product', 'acme', null, 'ben'),
  ('specs', 'acme', 'product', 'ben'),
  ('specs-2027', 'acme', 'specs', 'ben'),
  ('plans', 'globex', null, 'gus');

insert into docs values
  ('welcome', 'acme', 'handbook', 'ann', 'Welcome to Acme', 'published'),
  ('salaries', 'acme', 'handbook', 'ann', 'Salaries', 'draft'),
  ('roadmap', 'acme', 'specs-2027', 'ben', 'Roadmap 2027', 'draft'),
  ('ideas', 'acme', 'specs', 'dan', 'Ideas', 'draft'),
  ('takeover', 'globex', 'plans', 'gus', 'Buy Acme', 'published');

insert into comments values ('c1', 'welcome', 'dan', 'Nice');

insert into shares values ('folder:product', 'team:design', 'viewer', null);
