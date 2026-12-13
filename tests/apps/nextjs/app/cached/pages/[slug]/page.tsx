export const revalidate = 3600;

export const generateStaticParams = () => [];

export default function Page() {
  return <p>number {Math.random()}</p>;
}
