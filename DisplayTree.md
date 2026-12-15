
For the real preview part, that was postponed from step 7 to come later in 8.

Have a radio preview, like it the one on the PHP radio API, it follows the way how items are presented for the radios. Hence, you will need to create multiple translation/ mapping layers between "views" and API endpoints. You may want to do all translations in Go.
You may need to add filters to the API endpoints, e.g., filter stations and podcasts by category. Similar for RadioBrowser. See the display tree below: It has a tree like structure of the different view levels, children are indicated with tab and the parents end with →. Leaves (no →) are items to play/ listen. Hints are in [].


ROOT →
	Favorite Category [if any, else not exists] →
		Item [podcast (would open episodes), station (starts play) of category] One
		Item [podcast, station of category] Two
	Recent → [use the new last_streams table, this is a new feature, we drop "Meine zuletzt gehörten" from RadioBrowser]
		Item [podcast, station, radio browser item] 
		...
	Podcast →
		Podcast One →
			Episode One [of podcast one]
			Episode Two [of podcast one]
			...
		Podcast Two →
			*Episode One [new]
			Episode Two [already played]
			...
		Category One →
			Podcast Three →
				Episode One
				Episode Two 
				...
			Podcast Four →
				Episode One
				Episode Two 
	Radiosender →
		Category One →
			Station One 
			Station Two 
		Station Three 
		Category Two →
			Station Four
	Radio-Browser →
		Länder →
			AD - Andorra →
			AE - The United Arab Emirates →
			AF - Afghanistan →
			AG - Antigua And Barbuda →
			AI - Anguilla →
			AL - Albania →
			AM - Armenia →
			...
		Sprachen →
			english →
				Classic Vinyl HD
				Radio Armisa
				Christmas Hits Radio N
				...
				Nächste Seite →
			spanish →
			german →
			french →
			...
		Kategorien → [categories from Radio Browser]
			...
		Am meisten gehört →
			...
		Am höchsten bewertet →
			...
	Stream → [if enabled, build in roadmap step 11]
		Own Stream One
		Own Stream Two
	GUI-Code: Z9JU9 [the code to claim radio, user starts radio to Radio-API and sees a code to use in web interface]

