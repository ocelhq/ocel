actor Person {}

resource Team {}

resource Company {
  roles = ["admin", "member"];
  permissions = ["manage"];

  "manage" if "admin";
}

resource Folder {
  permissions = ["view", "add", "share"];
  roles = ["owner", "editor", "viewer"];
  relations = { company: Company, parent: Folder };

  "owner" if "admin" on "company";
  role if role on "parent";

  "editor" if "owner";
  "viewer" if "editor";

  "share" if "owner";
  "add" if "editor";
  "view" if "viewer";
}

resource Doc {
  permissions = ["view", "edit", "delete", "publish", "share", "lock"];
  roles = ["author", "owner", "editor", "viewer"];
  relations = { company: Company, folder: Folder };

  "owner" if "author";
  "owner" if "owner" on "folder";
  "editor" if "editor" on "folder";
  "viewer" if "viewer" on "folder";
  "editor" if "owner";
  "viewer" if "editor";

  "view" if "viewer";
  "view" if is_published(resource) and "member" on "company";
  "share" if "owner";
  "lock" if "admin" on "company";
}

# "not" doesn't work in the short form above, so these are written out in full.
has_permission(person: Person, "edit", doc: Doc) if
  has_role(person, "editor", doc) and
  not is_locked(doc);

has_permission(person: Person, "delete", doc: Doc) if
  has_role(person, "author", doc) and
  not is_locked(doc);

has_permission(person: Person, "delete", doc: Doc) if
  company matches Company and
  has_relation(doc, "company", company) and
  has_role(person, "admin", company) and
  not is_locked(doc);

has_permission(person: Person, "publish", doc: Doc) if
  company matches Company and
  has_relation(doc, "company", company) and
  has_role(person, "admin", company) and
  not has_role(person, "author", doc);

resource Comment {
  permissions = ["delete"];
  roles = ["author"];
  relations = { doc: Doc };

  "delete" if "author";
  "delete" if "edit" on "doc";
}

# Shared with a person or a team, for good or until a date.
has_role(person: Person, role: String, thing: Resource) if
  shared(person, role, thing);

has_role(person: Person, role: String, thing: Resource) if
  team matches Team and
  in_team(person, team) and
  shared(team, role, thing);

has_role(person: Person, role: String, thing: Resource) if
  until matches Integer and
  shared_until(person, role, thing, until) and
  until > @current_unix_time;

has_role(person: Person, role: String, thing: Resource) if
  team matches Team and
  until matches Integer and
  in_team(person, team) and
  shared_until(team, role, thing, until) and
  until > @current_unix_time;

# Roles customers make.
custom(person: Person, action: String, doc: Doc) if
  company matches Company and
  has_relation(doc, "company", company) and
  role matches CustomRole and
  role_allows(role, action, company) and
  has_custom_role(person, role);

has_permission(person: Person, "view", doc: Doc) if custom(person, "view", doc);
has_permission(person: Person, "edit", doc: Doc) if custom(person, "edit", doc) and not is_locked(doc);
has_permission(person: Person, "delete", doc: Doc) if custom(person, "delete", doc) and not is_locked(doc);
has_permission(person: Person, "publish", doc: Doc) if custom(person, "publish", doc) and not has_role(person, "author", doc);
has_permission(person: Person, "share", doc: Doc) if custom(person, "share", doc);
has_permission(person: Person, "lock", doc: Doc) if custom(person, "lock", doc);
