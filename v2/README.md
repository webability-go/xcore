XCore v2 for GO
=============================

[![Go Report Card](https://goreportcard.com/badge/github.com/webability-go/xcore)](https://goreportcard.com/report/github.com/webability-go/xcore)
[![GoDoc](https://godoc.org/github.com/webability-go/xcore/v2?status.png)](https://godoc.org/github.com/webability-go/xcore/v2)
[![GolangCI](https://golangci.com/badges/github.com/webability-go/xcore.svg)](https://golangci.com)

Minimum version of GO: 1.20

The XCore package is used to build basic object for programmation. for the WebAbility compatility code
For GO, the actual existing code includes:
- XCache: Application Memory Caches, thread safe.
- XDataset: Basic nested data structures for any purpose (template injection, configuration files, database records, etc) Support thread safe operations on thread safe structures (XDatasetTS and XDatasetCollectionTS)
- XLanguage: language dependent text tables, thread safe
- XTemplate: template system with meta language, thread safe cloning

Manuals are available on godoc.org [![GoDoc](https://godoc.org/github.com/webability-go/xcore/v2?status.png)](https://godoc.org/github.com/webability-go/xcore/v2)


TO DO, maybe:
=============
- XTemplate must concatenate strings after compilation
- Implements functions as data entry for template Execute (simple data or loop functions, can get backs anything, creates an interface)
Some improvements to check, later:
- XCache: activate persistant cache too (shared memory) ????? maybe not for go itself, but for instance to talk with other memory data used by other languages and apps, or to not loose the caches if the app is restarted.


Version Changes Control
=======================

v2.5.0 - 2026-12-04
* BEHAVIOR CHANGES (the API is 100% compatible, but check these before upgrading):
  - xtemplate: ??flag?? with a boolean false value is now a false condition: it renders [flag.false] if defined, else [flag.none], else nothing. Before, it fell back to the TRUE-case template [flag]. A boolean true still uses [flag.true] or [flag]; numbers are unchanged (0 is a value: [flag.0] or [flag]).
  - xdatasetcollection / xdatasetcollectionts: GetDataBool, GetDataInt and GetDataFloat now convert the value with the same rules as XDataset.GetBool / GetInt / GetFloat (before they only accepted the exact type and returned false otherwise). For instance a float64 read with GetDataInt now returns (int(f), true) instead of (0, false), and an existing non-nil string read with GetDataBool returns (true, true).
  - xtemplate: ExecuteSafe now returns an error when the sub-template nesting goes deeper than 64 levels (recursive or mutually-referencing templates). The (partial) output is the same as before; only the error is new.
* Errors are not ignored anymore:
  - xtemplate: Execute writes to the standard log any error reported by ExecuteSafe (uncompiled template, too deep nesting). The returned output is unchanged.
  - xtemplate: an unknown output filter ({{field|xyz}}) is not a compile error (existing templates keep loading and the value is still injected raw), but it is now reported in the standard log once, when the template is loaded.
  - xlanguage: new GetXMLSafe() returns the XML and the marshaling error; GetXML() now logs that error instead of discarding it.
* Fixes:
  - xtemplate: Execute(nil) with &&field:prefix&& or &&template:field&& references no longer panics.
  - xtemplate: @@ loops do not write .counter into the caller's data anymore (it is injected as an overlay level), so the same data can be executed concurrently without a "concurrent map writes" fatal error.
  - xtemplate: the |js filter now really escapes U+2028 and U+2029 as \u2028 and \u2029 (they were written unescaped).
  - xtemplate: the metalanguage regexp is compiled once for the package, and compile() parses the template in a single pass.
  - xcache: rewritten as a real LRU (container/list): the pile is always consistent with the items, Get moves the entry to the most recent position, a Get or Verify with an invalid Validator no longer deletes an entry that was replaced meanwhile, the cleaning also removes entries expired by their own TTL, and the zero value XCache{} is usable.
  - xlanguage: the zero value XLanguage{} is usable (Set, SetStatus, LoadString and LoadXMLString initialize the maps); Load* documented as a merge, not a full replace.
  - xcore: ??order?? documentation fixed (data level, [id].array, 2-parameter form, boolean false).
- New regression tests for all the above; coverage 97.2%.

v2.4.1 - 2026-08-22
- xtemplate: fixed a real bug in the ??field:template?? conditional element — when no [template].none subtemplate was defined, it silently fell back to rendering the TRUE-case template regardless of the field's actual value (`if tmp == nil { tmp = subt }`), making the condition inert. Now an absent .none correctly renders nothing, matching the documented behavior. Any existing template relying (knowingly or not) on this fallback to always show its ??field:template?? content must now define an explicit [template].none.
- xtemplate: corrected doc comment for ??order?? with 2 parameters — the second parameter names the subtemplate to call, it does NOT change the data level (that line was copy-pasted from the && reference element and never matched the real behavior).
- xtemplate: added TestMetaConditionFalseNoNoneTemplate regression test covering the fixed scenario.

v2.4.0 - 2026-05-20
- Minimum Go version is now 1.20
* Security audit and enhance race, locks and security problems
- xcache/Get funcion enhance to not race against rtime asignation of xcache entry
- xcache/mClean now quits the elements from the pile with calculated num, not last value of i (it's the same but more elegant), and remove only perc items
- xcache/Verify now use a snapshot to not lock many time the whole xache, and call the verify functions without locks
- xcache/Flush forgot to empty the pile too
- xcache/Set: Cleaning the cache after a Set if the are too much keys: only if more keys than the limit, not more or equal.
- removed LOG and debug entries for XCache (just losing time on tests)
- Generate new xcache_test with exhaustive tests of library including race
- xlanguage/LoadXMLString, ensure all variables access are into the lock, also Get/Set Name, Language
- xlanguage/Parse will not ignore anymore a wront language reading (Logged)
- xlanguage/XML generation will encode tags and attributes as they should be, always
- xlanguage/LoadString will lock the object only once, not for every value
- xlanguage/Load will accept only files < 10MB for memory security (big limit for text files you should not have problems)
- xlanguage/Load will check xml deep limits for security too (clarified in v2.5.0: there is no custom limit in xcore; the protection is the nesting depth limit built into Go's encoding/xml)
- xlanguage/io used instead of ioutil (deprecated)
- xlanguage/Load will defer file close
- xdataset: that path a>b>c now works even if the variables are not subsets (return nil)
- xdataset: convert values if possible
- xdataset: do not panic if collections are empty (Shift and Pop)
- xdataset: Clone now is really thread safe in case of recursivity
- xdataset/GetData race is fixed
- xdataset/String race is fixed (possible deadlock)
- All the code pass tests and race tests:  go test -race -run -v .

v2.3.2 - 2025-10-06
-----------------------
- Added missing Father copy into clonation of object. Added some protections on String and GoString functions for nil pointers.

v2.3.1 - 2025-10-06
-----------------------
- Added missing case in template use from upper level. Now working.

v2.3.0 - 2025-10-03
-----------------------
- XTemplate has now the ability to use templates from upper levels. Example:
[[a]]Template A[[]]
&&b&&
[[b]] Using template a: &&a&& [[]]
This will insert the template A into the template B, since template A is accessible for any sub templates. Just be carefull of infinite recursivity.

v2.2.3 - 2025-06-09
-----------------------
- Corrected a bug into xtemplate that made the conditional for sub templates with an array of dataset not working

v2.2.2 - 2023-10-12
-----------------------
- Added a security on the sub template .none for ?? meta language into XTemplate, to not try to use an inexistant template and throw a panic error.

v2.2.1 - 2023-09-29
-----------------------
- Added the missing sub template .none for ?? meta language into XTemplate.

v2.2.0 - 2023-08-31
-----------------------
- Added the parameter status to xlanguage XML and function to get/set the parameter.
- Added the function GetXML() to marshal the structure to an XML file.

v2.1.7 - 2023-06-15
-----------------------
- Added the missing counter for @@ meta language. Using {{.counter}} into the loop template, you can add the number of the dataset, 1-based.

v2.1.6 - 2023-05-25
-----------------------
- Bug corrected into GetCollection(id) function, if the dataset is not an XDatasetCollection, it should return nil, not a panic error

v2.1.5 - 2023-05-17
-----------------------
- Bump golang.org/x/text from 0.3.5 to 0.3.8 for security upgrade

v2.1.4 - 2023-05-17
-----------------------
- Bug corrected on @@ loops subtemplates, the .none template was not reach when the array is set but empty

v2.1.3 - 2022-09-02
-----------------------
- Bug corrected on XDataset.GetString() and XDatasetCollection.GetDataString(). 
  If the value is NIL int the dataset, it returns now "" and not "<nil>"

v2.1.2 - 2022-03-02
-----------------------
- XTemplate: Added = to metalanguage string tags to resolve also the paths (bug corrected).

v2.1.1 - 2022-03-01
-----------------------
- XTemplate: Added > to metalanguage string tags to resolve also the paths (bug corrected).

v2.1.0 - 2022-02-27
-----------------------
- XLanguage: bug corrected on unlock of stringload and loadFromFile (was blocking the system)
- XTemplate: The metalanguage keywords are now only recognized if they match authorized characters (for instance &&keyword&&), to avoid bugs in JS with && and || and !!.
- Print functions of time.Time corrected (as in go 1.17, the print format changes) into the *test.go test functions

v2.0.9 - 2021-11-25
-----------------------
- XCache modified to defer mutex unlocks instead of directly unlock into the code, to avoid dead locks in case of thread panic and crashes.
- XLanguage modified to defer mutex unlocks instead of directly unlock into the code, to avoid dead locks in case of thread panic and crashes.

v2.0.8 - 2021-05-18
-----------------------
- XTemplate is now clonable: newtemplate := template.Clone()

v2.0.7 - 2021-03-23
-----------------------
- []interface{} added to NewXDataset to be decoded as []map[string]interface{} because of decoded JSON


v2.0.5 - 2021-03-23
-----------------------
- function NewXDataset(data) and NewXDatasetCollection(data) added, to build XDatasets based on a classic map[string]interface{}
- XDatasetTS added to the manual
- XLanguage is now thread safe
- XTemplate: Error corrected in string() function (was saying XLanguage)
- Each cache entry is now able to manage its own TLL if set. New function SetTTL(id, duration)

v2.0.4 - 2020-04-13
-----------------------
- XLanguage: Added GetEntries() func (not thread safe yet)

v2.0.3 - 2020-04-08
-----------------------
- XLanguage: Error corrected on loadXMLString: the data was not loading correctly into the XLanguage object.

v2.0.1, v2.0.2 - 2020-03-29
-----------------------
- Version adjustment for github and go modules v2

v2.0.0 - 2020-03-29
-----------------------
- xdataset.go now as a coverage of 100% with xdataset_test.go
- XCache now uses R/W mutex
- New interfaces.go file to keep all the interfaces in it (XDatasetDef, XDatasetCollectionDef)
- New xdatasetts.go for thread safe dataset
- New xdatasetts_test.go for thread safe dataset tests
- New xdatasetcollection.go for the collection of dataset (separation from xdataset.go)
- New xdatasetcollection_test.go for collection tests
- New xdatasetcollectionts.go for thread safe dataset
- New xdatasetcollectionts_test.go for thread safe datasetcollection tests
- XLanguage is now thread safe with R/W mutexes

v1.1.0 - 2020-03-01
-----------------------
- Modularization of XCore
- XLanguage tests and examples are now conform to Go test units
- Implementation of XLanguage.String and XLanguage.GoString, removed Print
- XCache tests and examples are now conform to Go test units
- XDataset tests and examples are now conform to Go test units
- Implementation of XDataset.String and XDataset.GoString, removed Print
- Implementation of XDatasetCollection.String and XDatasetCollection.GoString, removed Print
- XTemplate tests and examples are now conform to Go test units
- Implementation of XTemplate.String and XTemplate.GoString, removed Print

v1.0.1 - 2020-02-10
-----------------------
- Documentation corrections
- Bug on String() and GoString() corrected

v1.0.0 - 2020-02-09
-----------------------
- Version leveling
- Documentation corrections
- Change functions Stringify() by String() and GoString() for language compatibility
- Tests functions enhanced

v0.3.1 - 2020-02-09
-----------------------
- XDatasetDef.Get must accept a path as key (id>id>id)
- XTemplates now resolve {{ fields with path id>id>id
- XTemplates now resolve @@ metalanguage with 1 and 2 Parameters
- XTemplates now resolve && metalanguage with 1,2 and 3 Parameters
- XTemplates now resolve ?? metalanguage with 1, and 2 Parameters
- XTemplates now resolve !! debug orders
- XTemplates now implements sub templates derivation (.none .first .last .(number) )
- Manuals for XCache, XLanguage and XTemplate written with reference of the metalanguage
- Examples for dataset and xtemplate added (working version)
- XDataset and XDatasetCollection .Stringify now prints also field names.

v0.3.0 - 2020-02-06
-----------------------
- The properties of XTemplateParam are now public so the full structure can be used to build other type of code based on the XTemplate rules
- The subtemplates IDs must be lowers, numbers and . - _ in sight of integration with other systems that can mix tags [[]] within the code

v0.2.3 - 2020-01-23
-----------------------
- Corrected a bug to avoid null pointer panic error if the array of data for XTemplate.Execute function is nil

v0.2.2 - 2019-12-21
-----------------------
- XLanguage now support golang x/text/language instead of direct iso 2 charater language
- godoc manuals for xlanguage, xdataset and xtemplate prepared

v0.2.1 - 2019-12-13
-----------------------
- XCache manual enhanced with examples

v0.2.0 - 2019-12-06
-----------------------
- XCache Code simplified to expose XCache definition as public, remove not usefull funcion (Get*)
- XCache 0.2.0 is not compatible with XCache 0.1.* , you may need to change your code
- Added more conversions between int-float-bool in XDataset.Get*

v0.1.2 - 2019-12-05
-----------------------
- Code cleaned to meet golangci standards, golint checks, more documentation.

V0.1.1 - 2019-11-05
-----------------------
- XCore Code comments enhanced to publish in godoc.org as libraries documentation

V0.1.0 - 2019-10-18
-----------------------
- Code cleaned to pass 100% of goreportcard.com. Card note added in this document

V0.0.9 - 2019-07-18
-----------------------
- Error corrected on XCache: removing an element from a slice when the element is the last one was causing out of bound index.
- XCache.maxitem = 0 (no number of elements limit) is corrected: it was not working

V0.0.8 - 2019-06-25
-----------------------
- Added Clone on XDatasetDef and XDataCollectionsetDef
- XDataset testunit added

V0.0.7 - 2019-03-06
-----------------------
- Time functions added to XDatasetDef and XDatasetCollectionDef interfaces, and XDataset and XDatasetCollection structures
- Manual for XCache finished
- Manual for XDataset finished
- Preformat for XLanguage manual
- Preformat for XTemplate manual

V0.0.6 - 2019-02-07
-----------------------
- Added xcache.GetId(), xcache.GetMax() and xcache.GetExpire()
- XCache Documentation modified

V0.0.5 - 2019-02-05
-----------------------
- Added conversion between types con XDataset.Get* functions
- Manuals for XDataSet and XTemplate complemented

V0.0.4 - 2019-01-06
-----------------------
- XDataset.Get* functions added to comply with any type of data of a dataset for templates, config, database record etc.
- XCache manual completed.

V0.0.3 - 2019-01-02
-----------------------
- Added XCache.Flush function
- Function XCache.Del implemented
- Function XCache.Clean implemented for expiration, and free some space
- Function XCache.Verify created
- Function XCache.SetValidator added, to check cache validity agains a validator function
- Files flags and code removed from XCache. If the cache is a file, the user should controls the files with its own Validator function (original funcions put in examples as a file validator). This lets a lots of flexibility to validate against any source of data (files, database, complex calculations, external streams, etc)
- XCache is ready for candidate release

V0.0.2 - 2018-12-17
-----------------------
- Creation of XCache with all set of functions.
- Creation of XLanguage with all set of functions.
- Creation of XTemplate with all set of functions. Basic work done
- Creation of a set of interfaces that XTemplate need to execute and inject the template,
- Creation of a basic XDataset and colection based on interfaces to build a set of data for the template.
- Added xcore.go with version number as constant

V0.0.1 - 2018-11-14
-----------------------
- First basic commit with XLanguage object created
