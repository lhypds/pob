pob-docs
--------

The docs of [Pob](https://github.com/lhypds/pob). Two note folders for [content-hub](https://github.com/gcc3/content-hub), each served as a site of its own:  

| Folder | Read at | What's in it |
|--------|---------|--------------|
| [pob/](pob) | [gcc3.com/pob/docs](https://gcc3.com/pob/docs) | Pob itself: the app, its settings, the CLI, the servers |
| [macropsl/](macropsl) | [gcc3.com/pob/macropsl/docs](https://gcc3.com/pob/macropsl/docs) | Macro PSL, the language a macro is written in: `Syntax`, and `Functions` with a page per function, named as it is called — `click()` |

In a note folder each folder is a category, each `.md` file in it a note.  
The number in front of a name is its place in the list, and is left out of the title.  
A link from one note to another in the same folder is written `[CLI](#Pob:CLI)` — the category and the note, without their numbers and with `_` for a space in the note's name.  
A link to a note in the other folder has that site's path in front: `[CLI](/pob/docs#Pob:CLI)`, `[click()](/pob/macropsl/docs#Functions:click())`.  
