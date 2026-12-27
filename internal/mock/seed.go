package mock

import (
	"strings"

	"chronomap/internal/model"
)

func c(id int, title, entity, place, summary, cat string, lon, lat float64, year, sig int, src string) model.Cohort {
	return model.Cohort{ID: id, Title: title, Entity: entity, Place: place, Summary: summary,
		Category: cat, Lon: lon, Lat: lat, Year: year, Significance: sig, Source: src}
}

func seedCohorts() []model.Cohort {
	w := "Wikipedia"
	return []model.Cohort{
		c(1, "Cave paintings at Lascaux", "Cro-Magnon people", "Lascaux", "Palaeolithic cave art in the Dordogne.", "art", 1.17, 45.05, -17000, 70, w),
		c(2, "Agriculture begins in the Fertile Crescent", "Neolithic farmers", "Fertile Crescent", "First domesticated crops and settled villages.", "economy", 40.0, 35.5, -9500, 85, w),
		c(3, "Unification of Egypt", "Narmer", "Memphis", "Upper and Lower Egypt united under one ruler.", "politics", 31.25, 29.85, -3100, 80, w),
		c(4, "Stonehenge main stage built", "Neolithic Britons", "Salisbury Plain", "Large sarsen stones raised.", "society", -1.83, 51.18, -2500, 60, w),
		c(5, "Code of Hammurabi", "Hammurabi", "Babylon", "One of the earliest written law codes.", "politics", 44.42, 32.54, -1754, 75, w),
		c(6, "Battle of Kadesh", "Ramesses II", "Kadesh", "Egypt and the Hittites fight the largest chariot battle.", "war", 36.52, 34.57, -1274, 65, w),
		c(7, "Founding of Rome (traditional)", "Romulus", "Rome", "Traditional date of the founding of the city.", "politics", 12.5, 41.9, -753, 70, w),
		c(8, "Battle of Marathon", "Athens", "Marathon", "Athenians repel the first Persian invasion.", "war", 23.96, 38.15, -490, 70, w),
		c(9, "Athenian democracy under Pericles", "Athens", "Athens", "Peak of the Athenian Golden Age.", "politics", 23.73, 37.98, -450, 75, w),
		c(10, "Conquests of Alexander the Great", "Alexander the Great", "Babylon", "Macedonian empire reaches India.", "war", 44.42, 32.54, -330, 90, w),
		c(11, "Qin unifies China", "Qin Shi Huang", "Xianyang", "First emperor of a unified China.", "politics", 108.7, 34.33, -221, 85, w),
		c(12, "Destruction of Carthage", "Roman Republic", "Carthage", "End of the Third Punic War.", "war", 10.32, 36.85, -146, 70, w),
		c(13, "Assassination of Julius Caesar", "Julius Caesar", "Rome", "Murdered by senators on the Ides of March.", "politics", 12.49, 41.89, -44, 85, w),
		c(14, "Silk Road opens under Han", "Han dynasty", "Chang'an", "Overland trade links China with the West.", "economy", 108.94, 34.27, -130, 80, w),
		c(15, "Crucifixion of Jesus (traditional)", "Jesus of Nazareth", "Jerusalem", "Central event of Christianity.", "religion", 35.23, 31.78, 33, 90, w),
		c(16, "Eruption of Vesuvius buries Pompeii", "Mount Vesuvius", "Pompeii", "Pompeii and Herculaneum destroyed.", "disaster", 14.49, 40.75, 79, 70, w),
		c(17, "Paper invented in China", "Cai Lun", "Luoyang", "Court official reports improved papermaking.", "technology", 112.45, 34.62, 105, 70, w),
		c(18, "Edict of Milan", "Constantine I", "Milan", "Christianity tolerated in the Roman Empire.", "religion", 9.19, 45.46, 313, 65, w),
		c(19, "Fall of the Western Roman Empire", "Odoacer", "Ravenna", "Last western emperor deposed.", "politics", 12.2, 44.42, 476, 85, w),
		c(20, "Hagia Sophia completed", "Justinian I", "Constantinople", "Great church of the Byzantine Empire.", "art", 28.98, 41.01, 537, 65, w),
		c(21, "Hijra to Medina", "Muhammad", "Medina", "Start of the Islamic calendar.", "religion", 39.61, 24.47, 622, 85, w),
		c(22, "Battle of Tours", "Charles Martel", "Tours", "Frankish victory halts the Umayyad advance.", "war", 0.69, 47.39, 732, 60, w),
		c(23, "Coronation of Charlemagne", "Charlemagne", "Rome", "Crowned emperor by Pope Leo III.", "politics", 12.45, 41.9, 800, 80, w),
		c(24, "House of Wisdom flourishes", "Abbasid Caliphate", "Baghdad", "Centre of translation and science.", "science", 44.36, 33.31, 830, 70, w),
		c(25, "Norse reach North America", "Leif Erikson", "L'Anse aux Meadows", "Viking settlement in Newfoundland.", "exploration", -55.53, 51.6, 1000, 65, w),
		c(26, "Battle of Hastings", "William the Conqueror", "Hastings", "Norman conquest of England.", "war", 0.49, 50.91, 1066, 80, w),
		c(27, "First Crusade captures Jerusalem", "Crusaders", "Jerusalem", "Crusader states established.", "war", 35.23, 31.78, 1099, 70, w),
		c(28, "Magna Carta sealed", "King John", "Runnymede", "Limits on royal power in England.", "politics", -0.56, 51.44, 1215, 70, w),
		c(29, "Mongols conquer Baghdad", "Hulagu Khan", "Baghdad", "End of the Abbasid Caliphate.", "war", 44.36, 33.31, 1258, 75, w),
		c(30, "Marco Polo reaches Khanbaliq", "Marco Polo", "Beijing", "Venetian traveller at the court of Kublai Khan.", "exploration", 116.4, 39.9, 1275, 60, w),
		c(31, "Black Death reaches Europe", "Yersinia pestis", "Messina", "Plague kills a third of Europe.", "disaster", 15.55, 38.19, 1347, 90, w),
		c(32, "Gutenberg prints the Bible", "Johannes Gutenberg", "Mainz", "Movable-type printing in Europe.", "technology", 8.27, 50.0, 1455, 90, w),
		c(33, "Fall of Constantinople", "Mehmed II", "Constantinople", "End of the Byzantine Empire.", "war", 28.98, 41.01, 1453, 85, w),
		c(34, "The Last Supper painted", "Leonardo da Vinci", "Milan", "Mural in Santa Maria delle Grazie, 1495-1498.", "art", 9.17, 45.47, 1495, 80, w),
		c(35, "Columbus lands in the Caribbean", "Christopher Columbus", "San Salvador", "First voyage across the Atlantic.", "exploration", -74.5, 24.1, 1492, 90, w),
		c(36, "Luther's Ninety-five Theses", "Martin Luther", "Wittenberg", "Start of the Reformation.", "religion", 12.65, 51.87, 1517, 80, w),
		c(37, "Magellan expedition circumnavigates", "Ferdinand Magellan", "Cebu", "First voyage around the globe.", "exploration", 123.9, 10.3, 1521, 75, w),
		c(38, "Copernicus publishes heliocentric model", "Nicolaus Copernicus", "Nuremberg", "De revolutionibus orbium coelestium.", "science", 11.08, 49.45, 1543, 80, w),
		c(39, "Galileo observes Jupiter's moons", "Galileo Galilei", "Padua", "Telescope changes astronomy.", "science", 11.88, 45.41, 1610, 75, w),
		c(40, "Newton publishes the Principia", "Isaac Newton", "London", "Laws of motion and gravitation.", "science", -0.13, 51.51, 1687, 90, w),
		c(41, "Steam engine improved by Watt", "James Watt", "Glasgow", "Start of the Industrial Revolution.", "technology", -4.25, 55.86, 1769, 80, w),
		c(42, "Declaration of Independence", "Thirteen Colonies", "Philadelphia", "United States declares independence.", "politics", -75.16, 39.95, 1776, 85, w),
		c(43, "Storming of the Bastille", "French revolutionaries", "Paris", "Start of the French Revolution.", "politics", 2.35, 48.85, 1789, 85, w),
		c(44, "Battle of Waterloo", "Napoleon", "Waterloo", "Final defeat of Napoleon.", "war", 4.4, 50.68, 1815, 75, w),
		c(45, "Darwin publishes On the Origin of Species", "Charles Darwin", "London", "Theory of evolution by natural selection.", "science", -0.13, 51.51, 1859, 90, w),
		c(46, "Opening of the Suez Canal", "Ferdinand de Lesseps", "Port Said", "Sea route between Europe and Asia shortened.", "economy", 32.3, 31.26, 1869, 65, w),
		c(47, "First powered flight", "Wright brothers", "Kitty Hawk", "Twelve seconds in the air.", "technology", -75.7, 36.07, 1903, 85, w),
		c(48, "Outbreak of World War I", "Great powers", "Sarajevo", "Assassination of Archduke Franz Ferdinand.", "war", 18.41, 43.86, 1914, 90, w),
		c(49, "Russian Revolution", "Bolsheviks", "Petrograd", "Soviet state founded.", "politics", 30.32, 59.94, 1917, 85, w),
		c(50, "Discovery of penicillin", "Alexander Fleming", "London", "First true antibiotic.", "science", -0.13, 51.51, 1928, 80, w),
		c(51, "Start of World War II in Europe", "Nazi Germany", "Gdansk", "Invasion of Poland.", "war", 18.65, 54.35, 1939, 95, w),
		c(52, "Atomic bombing of Hiroshima", "United States", "Hiroshima", "First nuclear weapon used in war.", "war", 132.45, 34.39, 1945, 95, w),
		c(53, "Independence of India", "Indian National Congress", "Delhi", "End of British rule.", "politics", 77.21, 28.61, 1947, 80, w),
		c(54, "Sputnik 1 launched", "Soviet Union", "Baikonur", "First artificial satellite.", "technology", 63.31, 45.92, 1957, 85, w),
		c(55, "Apollo 11 lands on the Moon", "NASA", "Moon (Sea of Tranquility)", "20 July 1969; mapped to Cape Canaveral launch site.", "exploration", -80.6, 28.57, 1969, 95, w),
		c(56, "Fall of the Berlin Wall", "East Germany", "Berlin", "Start of German reunification.", "politics", 13.4, 52.52, 1989, 85, w),
		c(57, "World Wide Web proposed", "Tim Berners-Lee", "Geneva", "Hypertext system at CERN.", "technology", 6.14, 46.2, 1989, 85, w),
		c(58, "Indian Ocean tsunami", "Indian Ocean", "Banda Aceh", "Earthquake and tsunami kill about 230,000.", "disaster", 95.32, 5.55, 2004, 75, w),
		c(59, "Global financial crisis", "Lehman Brothers", "New York", "Worldwide banking crisis.", "economy", -74.0, 40.71, 2008, 75, w),
		c(60, "Higgs boson observed", "CERN", "Geneva", "Last missing particle of the Standard Model.", "science", 6.14, 46.2, 2012, 75, w),
	}
}

// proposal is a candidate before it gets an id.
type proposal struct {
	model.Cohort
	Confidence float64
}

type topic struct {
	keys  []string
	items []proposal
}

func p(title, entity, place, summary, cat string, lon, lat float64, year, sig int, src string, conf float64) proposal {
	return proposal{Cohort: model.Cohort{Title: title, Entity: entity, Place: place, Summary: summary,
		Category: cat, Lon: lon, Lat: lat, Year: year, Significance: sig, Source: src}, Confidence: conf}
}

var topics = []topic{
	{[]string{"silk road", "silk", "trade", "caravan"}, []proposal{
		p("Zhang Qian's mission to the West", "Zhang Qian", "Samarkand", "Envoy of Emperor Wu opens contacts with Central Asia.", "exploration", 66.96, 39.65, -138, 70, "Wikipedia", 0.92),
		p("Roman silk trade peaks", "Roman Empire", "Alexandria", "Chinese silk reaches Rome via Parthian middlemen.", "economy", 29.92, 31.2, 100, 60, "Wikipedia", 0.81),
		p("Sogdian merchant networks", "Sogdians", "Dunhuang", "Sogdian traders dominate overland commerce.", "economy", 94.66, 40.14, 600, 55, "Wikipedia", 0.74),
		p("Caravanserai of Rabat-i Malik built", "Karakhanids", "Navoiy", "Staging post on the Silk Road.", "economy", 65.38, 40.08, 1078, 45, "Wikipedia", 0.58),
		p("Black Death follows the trade routes", "Mongol trade network", "Caffa", "Plague spreads from Caffa to Mediterranean ports.", "disaster", 35.38, 45.03, 1346, 80, "Wikipedia", 0.88),
	}},
	{[]string{"black death", "plague", "pandemic"}, []proposal{
		p("Plague of Justinian", "Justinian I", "Constantinople", "First great plague pandemic in Europe.", "disaster", 28.98, 41.01, 541, 80, "Wikipedia", 0.9),
		p("Black Death reaches England", "Kingdom of England", "Melcombe Regis", "Arrives at a Dorset port.", "disaster", -2.46, 50.61, 1348, 70, "Wikipedia", 0.85),
		p("Peasants' Revolt after plague labour shortages", "Wat Tyler", "London", "Rising against poll taxes.", "society", -0.09, 51.51, 1381, 60, "Wikipedia", 0.66),
		p("Great Plague of London", "City of London", "London", "Last major English plague epidemic.", "disaster", -0.09, 51.51, 1665, 55, "Wikipedia", 0.5),
	}},
	{[]string{"rome", "roman", "caesar", "empire"}, []proposal{
		p("Battle of Actium", "Octavian", "Actium", "Octavian defeats Antony and Cleopatra.", "war", 20.74, 38.95, -31, 75, "Wikipedia", 0.93),
		p("Augustus becomes first emperor", "Augustus", "Rome", "Principate established.", "politics", 12.49, 41.89, -27, 85, "Wikipedia", 0.95),
		p("Colosseum opens", "Titus", "Rome", "Amphitheatre inaugurated with 100 days of games.", "society", 12.49, 41.89, 80, 60, "Wikipedia", 0.87),
		p("Hadrian's Wall begun", "Hadrian", "Hadrian's Wall", "Northern frontier of Roman Britain.", "politics", -2.6, 55.0, 122, 55, "Wikipedia", 0.8),
		p("Constantinople founded as capital", "Constantine I", "Constantinople", "Capital moves east.", "politics", 28.98, 41.01, 330, 70, "Wikipedia", 0.62),
	}},
	{[]string{"viking", "norse", "vikings"}, []proposal{
		p("Raid on Lindisfarne", "Norse raiders", "Lindisfarne", "Start of the Viking Age in England.", "war", -1.8, 55.67, 793, 65, "Wikipedia", 0.9),
		p("Rollo receives Normandy", "Rollo", "Rouen", "Treaty of Saint-Clair-sur-Epte.", "politics", 1.1, 49.44, 911, 55, "Wikipedia", 0.78),
		p("Althing founded", "Icelandic settlers", "Thingvellir", "Oldest surviving parliament.", "politics", -21.12, 64.26, 930, 60, "Wikipedia", 0.72),
	}},
	{[]string{"space", "moon", "rocket", "nasa"}, []proposal{
		p("Yuri Gagarin orbits the Earth", "Yuri Gagarin", "Baikonur", "First human in space.", "exploration", 63.31, 45.92, 1961, 90, "Wikipedia", 0.97),
		p("Apollo 13 emergency", "NASA", "Cape Canaveral", "Crew returns after an oxygen tank failure.", "exploration", -80.6, 28.57, 1970, 65, "Wikipedia", 0.91),
		p("Hubble Space Telescope launched", "NASA", "Cape Canaveral", "Orbital observatory.", "science", -80.6, 28.57, 1990, 70, "Wikipedia", 0.84),
		p("Sputnik 1 launched", "Soviet Union", "Baikonur", "The Soviet Union puts the first artificial satellite into orbit; it repeats a cohort already on the map.", "technology", 63.31, 45.92, 1957, 85, "Wikipedia", 0.95),
	}},
}

// researchPool returns proposals whose topic matches the text; if none match
// but the text names a known place or entity of the seed data, nothing is returned.
func researchPool(text string) []proposal {
	t := strings.ToLower(text)
	var out []proposal
	for _, tp := range topics {
		for _, k := range tp.keys {
			if strings.Contains(t, k) {
				out = append(out, tp.items...)
				break
			}
		}
	}
	return out
}
