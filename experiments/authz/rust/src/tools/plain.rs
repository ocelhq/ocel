use anyhow::Result;
use async_trait::async_trait;
use sqlx::query_scalar;

use crate::authz::{Authz, DOC_ACTIONS, Kind, Thing, Who};
use crate::store::{Doc, Facts, Folder, Store};

pub struct Plain {
    pub store: Store,
}

fn can_folder(me: &Facts, action: &str, folder: &Folder) -> bool {
    if me.company_id != folder.company_id {
        return false;
    }
    let owner = me.role == "admin" || me.owns.contains(&folder.id);
    let editor = owner || me.edits_folders.contains(&folder.id);
    match action {
        "view" => editor || me.views_folders.contains(&folder.id),
        "add" => editor,
        "share" => owner,
        _ => false,
    }
}

fn can_doc(me: &Facts, action: &str, doc: &Doc) -> bool {
    let author = doc.author_id == me.id;
    if me.company_id != doc.company_id
        || (doc.locked && matches!(action, "edit" | "delete"))
        || (author && action == "publish")
    {
        return false;
    }
    if me.role == "admin" || me.actions.iter().any(|one| one == action) {
        return true;
    }

    let owner = author || me.owns.contains(&doc.folder_id);
    let editor = owner || me.edits_docs.contains(&doc.id) || me.edits_folders.contains(&doc.folder_id);
    let viewer = editor || me.views_docs.contains(&doc.id) || me.views_folders.contains(&doc.folder_id);
    match action {
        "view" => viewer || (doc.status == "published" && me.role == "member"),
        "edit" => editor,
        "share" => owner,
        "delete" => author,
        _ => false,
    }
}

#[async_trait]
impl Authz for Plain {
    async fn can(&self, who: &Who, action: &str, thing: &Thing) -> Result<bool> {
        let Some(me) = self.store.facts(&who.id).await? else { return Ok(false) };
        if !who.agent_can(action) {
            return Ok(false);
        }
        Ok(match thing.kind {
            Kind::Company => me.company_id == thing.id && me.role == "admin",
            Kind::Folder => self.store.folder(&thing.id).await?.is_some_and(|folder| can_folder(&me, action, &folder)),
            Kind::Doc => self.store.doc(&thing.id).await?.is_some_and(|doc| can_doc(&me, action, &doc)),
            Kind::Comment => {
                let found = self.store.comment(&thing.id).await?;
                found.is_some_and(|(comment, doc)| comment.author_id == me.id || can_doc(&me, "edit", &doc))
            }
        })
    }

    async fn allowed(&self, who: &Who, doc: &str) -> Result<Vec<String>> {
        let (Some(me), Some(doc)) = (self.store.facts(&who.id).await?, self.store.doc(doc).await?) else {
            return Ok(vec![]);
        };
        let allowed = DOC_ACTIONS.into_iter().filter(|action| who.agent_can(action) && can_doc(&me, action, &doc));
        Ok(allowed.map(String::from).collect())
    }

    /// The same rule as can_doc for "view", written again for the database.
    async fn docs(&self, who: &Who) -> Result<Vec<String>> {
        let Some(me) = self.store.facts(&who.id).await? else { return Ok(vec![]) };
        if !who.agent_can("view") {
            return Ok(vec![]);
        }
        let sql = "
            select id from docs
            where company_id = $1 and (
                $2
                or author_id = $3
                or folder_id = any ($4)
                or id = any ($5)
                or (status = 'published' and $6)
            )";
        Ok(query_scalar(sql)
            .bind(me.company_id)
            .bind(me.role == "admin" || me.actions.iter().any(|one| one == "view"))
            .bind(me.id)
            .bind([me.owns, me.edits_folders, me.views_folders].concat())
            .bind([me.edits_docs, me.views_docs].concat())
            .bind(me.role == "member")
            .fetch_all(&self.store.db)
            .await?)
    }

    async fn people(&self, doc: &str) -> Result<Vec<String>> {
        let mut people = vec![];
        for id in self.store.colleagues(doc).await? {
            if self.can(&Who::person(&id), "view", &Thing::doc(doc)).await? {
                people.push(id);
            }
        }
        Ok(people)
    }
}
