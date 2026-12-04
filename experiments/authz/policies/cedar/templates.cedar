// The app fills one of these in for every folder owner, every share and every role a customer makes.

@id("owner")
permit (
  principal == ?principal,
  action in [Action::"view", Action::"edit", Action::"share", Action::"add"],
  resource in ?resource
);

@id("owner_comments")
permit (principal == ?principal, action == Action::"delete", resource is Comment in ?resource);

@id("editor")
permit (
  principal in ?principal,
  action in [Action::"view", Action::"edit", Action::"add"],
  resource in ?resource
);

@id("editor_comments")
permit (principal in ?principal, action == Action::"delete", resource is Comment in ?resource);

@id("viewer")
permit (principal in ?principal, action == Action::"view", resource in ?resource);

@id("can_view")
permit (principal in ?principal, action == Action::"view", resource is Doc in ?resource);

@id("can_edit")
permit (principal in ?principal, action == Action::"edit", resource is Doc in ?resource);

@id("can_edit_comments")
permit (principal in ?principal, action == Action::"delete", resource is Comment in ?resource);

@id("can_delete")
permit (principal in ?principal, action == Action::"delete", resource is Doc in ?resource);

@id("can_publish")
permit (principal in ?principal, action == Action::"publish", resource is Doc in ?resource);

@id("can_share")
permit (principal in ?principal, action == Action::"share", resource is Doc in ?resource);

@id("can_lock")
permit (principal in ?principal, action == Action::"lock", resource is Doc in ?resource);
