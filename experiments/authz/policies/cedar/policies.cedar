permit (principal, action, resource)
when { principal.role == "admin" && resource in principal.company };

permit (principal, action == Action::"view", resource is Doc)
when { principal.role == "member" && resource.published && resource in principal.company };

permit (
  principal,
  action in [Action::"view", Action::"edit", Action::"delete", Action::"share"],
  resource is Doc
)
when { resource.author == principal };

permit (principal, action == Action::"delete", resource is Comment)
when { resource.author == principal || resource.doc.author == principal };

// A forbid always wins.
forbid (principal, action in [Action::"edit", Action::"delete"], resource is Doc)
when { resource.locked };

forbid (principal, action == Action::"delete", resource is Comment)
when { resource.doc.locked && resource.author != principal };

forbid (principal, action == Action::"publish", resource is Doc)
when { resource.author == principal };

// What an agent may do. A policy can't turn the action into text, so the app sends its name too.
forbid (principal, action, resource)
when { context has only && !context.only.contains(context.action) };
