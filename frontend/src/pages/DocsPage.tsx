import { Accordion, Anchor, Box, Code, Container, Grid, List, Stack, Table, Text, Title } from '@mantine/core';
import type { ReactNode } from 'react';
import { Link } from 'react-router';
import type { DeploymentStatus } from '../api/deployments';
import { StatusBadge } from '../components/StatusBadge';

const sections = [
  { id: 'prvi-koraki', title: 'Prvi koraki' },
  { id: 'nova-namestitev', title: 'Nova namestitev' },
  { id: 'stanja', title: 'Stanja namestitev' },
  { id: 'upravljanje', title: 'Upravljanje namestitve' },
  { id: 'dostop', title: 'Dostop do aplikacije' },
  { id: 'vprasanja', title: 'Pogosta vprašanja' },
];

const statuses: { status: DeploymentStatus; text: string }[] = [
  { status: 'pending', text: 'Oblak prenaša sliko in zaganja kontejner. Prvi prenos velike slike lahko traja nekaj minut.' },
  { status: 'running', text: 'Aplikacija deluje in je dosegljiva na svojem naslovu.' },
  { status: 'stopped', text: 'Namestitev ste ustavili sami. Kadarkoli jo lahko znova zaženete.' },
  { status: 'failed', text: 'Namestitev se ni zagnala ali se je nepričakovano ustavila. Razlog je izpisan na strani namestitve in v dnevniku.' },
];

export function DocsPage() {
  return (
    <Container size="lg" py={48}>
      <Grid gap={48}>
        <Grid.Col span={{ base: 12, md: 3 }} visibleFrom="md">
          <Box pos="sticky" top={96}>
            <Text fw={600} size="sm" mb="xs">
              Vsebina
            </Text>
            <Stack gap={6}>
              {sections.map((s) => (
                <Anchor key={s.id} href={`#${s.id}`} size="sm" c="dimmed">
                  {s.title}
                </Anchor>
              ))}
            </Stack>
          </Box>
        </Grid.Col>

        <Grid.Col span={{ base: 12, md: 9 }}>
          <Stack gap="xl" maw={760}>
            <div>
              <Title order={1}>Dokumentacija</Title>
              <Text c="dimmed" mt="xs">
                Vse, kar potrebujete za zagon svoje prve aplikacije v Oblaku.
              </Text>
            </div>

            <Section id="prvi-koraki" title="Prvi koraki">
              <List type="ordered" spacing="xs">
                <List.Item>
                  <Anchor component={Link} to="/register">
                    Ustvarite uporabniški račun
                  </Anchor>{' '}
                  z e-naslovom in geslom (vsaj 8 znakov).
                </List.Item>
                <List.Item>
                  Na strani <b>Projekti</b> kliknite <b>Nov projekt</b>. Projekt združuje namestitve, ki spadajo skupaj,
                  npr. spletno stran in njeno podatkovno bazo.
                </List.Item>
                <List.Item>
                  V projektu kliknite <b>Nova namestitev</b> in zaženite svojo prvo aplikacijo.
                </List.Item>
              </List>
            </Section>

            <Section id="nova-namestitev" title="Nova namestitev">
              <Text>Namestitev je ena aplikacija, ki teče v Docker kontejnerju. Ob ustvarjanju izpolnite:</Text>
              <Table withTableBorder mt="sm" verticalSpacing="sm">
                <Table.Tbody>
                  <Field name="Ime">Poljubno ime, edinstveno znotraj projekta, npr. <Code>spletna-stran</Code>.</Field>
                  <Field name="Docker strežnik">
                    Vaš lasten virtualni strežnik, na katerem teče namestitev: obstoječi ali nov, ki ga ustvarimo skupaj z
                    namestitvijo. Na enem strežniku lahko teče več namestitev iz različnih projektov. Plačate paket
                    strežnika, glejte{' '}
                    <Anchor component={Link} to="/pricing">
                      cenik
                    </Anchor>
                    .
                  </Field>
                  <Field name="Slika">
                    Ime Docker slike, npr. <Code>nginx:alpine</Code>, <Code>httpd:2.4</Code> ali <Code>ghost:5</Code>.
                    Slike se prenesejo iz Docker Huba.
                  </Field>
                  <Field name="Vrata v kontejnerju">
                    Vrata, na katerih posluša aplikacija v sliki: za <Code>nginx</Code> in <Code>httpd</Code> so to 80,
                    za <Code>ghost</Code> 2368. Podatek najdete v opisu slike na Docker Hubu.
                  </Field>
                  <Field name="Okoljske spremenljivke">
                    Nastavitve aplikacije v obliki <Code>IME=vrednost</Code>, npr. <Code>APP_ENV=production</Code>.
                    Imena smejo vsebovati le črke, številke in podčrtaj.
                  </Field>
                </Table.Tbody>
              </Table>
            </Section>

            <Section id="stanja" title="Stanja namestitev">
              <Table withTableBorder verticalSpacing="sm">
                <Table.Tbody>
                  {statuses.map((s) => (
                    <Table.Tr key={s.status}>
                      <Table.Td w={140}>
                        <StatusBadge status={s.status} />
                      </Table.Td>
                      <Table.Td>{s.text}</Table.Td>
                    </Table.Tr>
                  ))}
                </Table.Tbody>
              </Table>
              <Text size="sm" c="dimmed" mt="xs">
                Stanje se osvežuje samodejno, zato strani ni treba ponovno nalagati.
              </Text>
            </Section>

            <Section id="upravljanje" title="Upravljanje namestitve">
              <List spacing="xs">
                <List.Item>
                  <b>Ustavi</b> ustavi delujočo namestitev. Ustavljene namestitve ne štejejo v mesečni strošek.
                </List.Item>
                <List.Item>
                  <b>Zaženi</b> znova zažene ustavljeno namestitev. Pri namestitvi z napako jo namesti na novo.
                </List.Item>
                <List.Item>
                  <b>Ponovno zaženi</b> ustavi in takoj znova zažene delujočo namestitev.
                </List.Item>
                <List.Item>
                  <b>Izbriši</b> ustavi in odstrani kontejner. Tega ni mogoče razveljaviti.
                </List.Item>
              </List>
              <Text mt="sm">
                Na strani namestitve je tudi <b>dnevnik</b>: zadnjih 200 vrstic izpisa aplikacije, ki se samodejno
                osvežuje. Če ima namestitev napako, najprej poglejte tja.
              </Text>
            </Section>

            <Section id="dostop" title="Dostop do aplikacije">
              <Text>
                Vsaka namestitev dobi svoja vrata med 20000 in 20999 na svojem Docker strežniku. Naslov, npr.{' '}
                <Code>http://10.20.0.15:20000</Code>, je prikazan v seznamu namestitev in na strani namestitve.
              </Text>
              <Text mt="sm">
                Namestitve, ustvarjene pred Docker strežniki, tečejo lokalno in so iz varnostnih razlogov dosegljive
                samo z računalnika, na katerem teče Oblak.
              </Text>
            </Section>

            <Section id="vprasanja" title="Pogosta vprašanja">
              <Accordion variant="separated">
                <Faq q="Zakaj se namestitev tako dolgo pripravlja?">
                  Ob prvi uporabi slike jo mora Oblak prenesti z interneta, kar je pri večjih slikah in počasni povezavi
                  lahko nekaj minut. Naslednje namestitve iste slike se zaženejo v nekaj sekundah.
                </Faq>
                <Faq q="Zakaj ima moja namestitev napako?">
                  Najpogostejša razloga sta napačno ime slike (slika ne obstaja) in aplikacija, ki se takoj po zagonu
                  ustavi. Razlog je izpisan na strani namestitve, podrobnosti pa v dnevniku. Ko težavo odpravite,
                  kliknite <b>Zaženi</b>.
                </Faq>
                <Faq q="Moja namestitev deluje, a naslov se ne odpre.">
                  Preverite, ali so <b>vrata v kontejnerju</b> prava. Če aplikacija posluša na drugih vratih, kot ste jih
                  vpisali, se naslov ne bo odzval.
                </Faq>
                <Faq q="Ali lahko namestitev spremenim?">
                  Ne. Namestitve po ustvarjanju ni mogoče urejati. Izbrišite jo in ustvarite novo z novimi nastavitvami.
                </Faq>
                <Faq q="Kako izbrišem uporabniški račun?">
                  Na strani <b>Profil</b> kliknite <b>Izbriši uporabniški račun</b> in potrdite z geslom. Izbrisani bodo
                  tudi vsi vaši projekti in namestitve.
                </Faq>
              </Accordion>
            </Section>
          </Stack>
        </Grid.Col>
      </Grid>
    </Container>
  );
}

function Section({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    // scrollMarginTop keeps the heading clear of the fixed header when jumping to #id.
    <Box component="section" id={id} style={{ scrollMarginTop: 88 }}>
      <Title order={2} mb="sm">
        {title}
      </Title>
      {children}
    </Box>
  );
}

function Field({ name, children }: { name: string; children: ReactNode }) {
  return (
    <Table.Tr>
      <Table.Td w={180} fw={600} valign="top">
        {name}
      </Table.Td>
      <Table.Td>{children}</Table.Td>
    </Table.Tr>
  );
}

function Faq({ q, children }: { q: string; children: ReactNode }) {
  return (
    <Accordion.Item value={q}>
      <Accordion.Control>{q}</Accordion.Control>
      <Accordion.Panel>{children}</Accordion.Panel>
    </Accordion.Item>
  );
}
