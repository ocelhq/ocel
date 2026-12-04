package app

# input.user     what the person holds, worked out by the app: role, owns, editsFolders, actions, ...
# input.only     what an agent may do, missing when a person asks for themselves
# input.docs     the doc. It's called "docs" because OPA names the table after it when it writes SQL.
# input.folder, input.comment, input.company

user := input.user

doc contains action if {
	some action in allowed
	not denied[action]
	not refused(action)
}

# One rule, used both for checking a doc and for listing docs.
view if {
	input.docs.companyId == user.companyId
	user.role == "admin"
}

view if {
	input.docs.companyId == user.companyId
	"view" in user.actions
}

view if {
	input.docs.companyId == user.companyId
	input.docs.status == "published"
	user.role == "member"
}

view if {
	input.docs.companyId == user.companyId
	input.docs.authorId == user.id
}

view if {
	input.docs.companyId == user.companyId
	input.docs.folderId in array.concat(user.owns, array.concat(user.editsFolders, user.viewsFolders))
}

view if {
	input.docs.companyId == user.companyId
	input.docs.id in array.concat(user.editsDocs, user.viewsDocs)
}

list if {
	not refused("view")
	view
}

same_company if input.docs.companyId == user.companyId

author if input.docs.authorId == user.id

owner if input.docs.folderId in user.owns

editor if input.docs.folderId in user.editsFolders

editor if input.docs.id in user.editsDocs

allowed contains "view" if view

allowed contains action if {
	same_company
	user.role == "admin"
	some action in ["edit", "delete", "publish", "share", "lock"]
}

allowed contains action if {
	same_company
	some action in user.actions
}

allowed contains action if {
	same_company
	author
	some action in ["edit", "delete", "share"]
}

allowed contains action if {
	same_company
	owner
	some action in ["edit", "share"]
}

allowed contains "edit" if {
	same_company
	editor
}

denied contains action if {
	input.docs.locked
	some action in ["edit", "delete"]
}

denied contains "publish" if author

refused(action) if {
	input.only
	not action in input.only
}

folder contains action if {
	input.folder.companyId == user.companyId
	some action in folder_allowed
	not refused(action)
}

folder_allowed contains action if {
	user.role == "admin"
	some action in ["view", "add", "share"]
}

folder_allowed contains action if {
	input.folder.id in user.owns
	some action in ["view", "add", "share"]
}

folder_allowed contains action if {
	input.folder.id in user.editsFolders
	some action in ["view", "add"]
}

folder_allowed contains "view" if input.folder.id in user.viewsFolders

comment contains "delete" if {
	input.comment.authorId == user.id
	not refused("delete")
}

comment contains "delete" if {
	"edit" in allowed
	not denied.edit
	not refused("delete")
}

company contains "manage" if {
	input.company.id == user.companyId
	user.role == "admin"
	not refused("manage")
}
