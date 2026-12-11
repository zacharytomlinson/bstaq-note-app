-- Schema captured from an initialized v0.1.0 database.
CREATE TABLE `organizations` (`id` integer,`domain` text NOT NULL,PRIMARY KEY (`id`),CONSTRAINT `chk_organizations_id` CHECK (id = 1));
CREATE TABLE `users` (`id` text NOT NULL,`email` text NOT NULL,`credential_hash` blob NOT NULL,PRIMARY KEY (`id`),CONSTRAINT `uni_users_email` UNIQUE (`email`),CONSTRAINT `uni_users_credential_hash` UNIQUE (`credential_hash`),CONSTRAINT `chk_users_credential_hash` CHECK (length(credential_hash) = 32));
CREATE TABLE `teams` (`id` integer PRIMARY KEY AUTOINCREMENT,`name` text NOT NULL,CONSTRAINT `uni_teams_name` UNIQUE (`name`));
CREATE TABLE `team_memberships` (`user_id` text NOT NULL,`team_id` integer NOT NULL,PRIMARY KEY (`user_id`,`team_id`),CONSTRAINT `fk_team_memberships_user` FOREIGN KEY (`user_id`) REFERENCES `users`(`id`),CONSTRAINT `fk_team_memberships_team` FOREIGN KEY (`team_id`) REFERENCES `teams`(`id`));
CREATE INDEX `idx_team_memberships_team_id` ON `team_memberships`(`team_id`);
CREATE TABLE `notes` (`id` integer PRIMARY KEY AUTOINCREMENT,`owner_id` text NOT NULL,`title` text NOT NULL,`content` text NOT NULL,`created_at` datetime NOT NULL,`updated_at` datetime NOT NULL,`lock_owner_id` text,`lock_token_hash` blob,`lock_expires_at` datetime,CONSTRAINT `fk_notes_owner` FOREIGN KEY (`owner_id`) REFERENCES `users`(`id`),CONSTRAINT `fk_notes_lock_owner` FOREIGN KEY (`lock_owner_id`) REFERENCES `users`(`id`),CONSTRAINT `lease_complete` CHECK ((lock_owner_id IS NULL AND lock_token_hash IS NULL AND lock_expires_at IS NULL) OR (lock_owner_id IS NOT NULL AND lock_token_hash IS NOT NULL AND length(lock_token_hash) = 32 AND lock_expires_at IS NOT NULL)));
CREATE INDEX `idx_notes_updated_at` ON `notes`(`updated_at`);
CREATE INDEX `idx_notes_created_at` ON `notes`(`created_at`);
CREATE INDEX `idx_notes_owner_id` ON `notes`(`owner_id`);
CREATE TABLE `note_shares` (`note_id` integer NOT NULL,`team_id` integer NOT NULL,`can_edit` numeric NOT NULL,PRIMARY KEY (`note_id`,`team_id`),CONSTRAINT `fk_note_shares_note` FOREIGN KEY (`note_id`) REFERENCES `notes`(`id`) ON DELETE CASCADE,CONSTRAINT `fk_note_shares_team` FOREIGN KEY (`team_id`) REFERENCES `teams`(`id`));
CREATE INDEX `idx_note_shares_team_id` ON `note_shares`(`team_id`);
PRAGMA user_version=1;
