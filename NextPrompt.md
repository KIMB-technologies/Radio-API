MANUAL:
---> Do a new SSL cert without www. for https://kimb-technologies.eu/radio-api
---> Change names/ links of imports


Why do we have a config/config.go that defines the config structure and its defaults and then a config/write.go that writes a fixed string as INI, it should generate the config INI from the currently applied config, i.e., the default values. If config is set via env (any key), do not write a file at all.

We will postpone the real preview feature, rename the current one as "edit" instead of "preview". 

The user interface part: 

- The interface has no way to add or manage categories: Manage the stations and podcasts, like now, but include a way to add, favorite, remove categories.
- Provide a way for users to merge and unmerge their radios. 
- The list of radios a user sees should not show the full MAC and RID, show some first digits and then ***; the Code can be fully visible.
- Users should be able to unclaim their radio.

The admin interface part: 
- full MAC and RID shall be visible here (as it is currently)
- I do not understand why we have radios.own_state and radio_merges (radio_id, target_radio_id). Wouldn't it be if in radio_merges the radio_id maps to a target_radio_id than then radio_id itself, the radio has radios.own_state=False. If yes, drop the radios.own_state field, as it is duplicate data that needs be kept in sync.
- Admins should be able to unmerge radios (maybe just by using unclaim, i.e., set user_id to "")

   